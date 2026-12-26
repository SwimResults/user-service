package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/swimresults/user-service/apns"
	"golang.org/x/net/http2"
)

const apnsTopic = "de.logilutions.SwimResults"
const apnsSandboxUrl = "https://api.sandbox.push.apple.com:443"

var apnsUrl = os.Getenv("SR_APNS_URL")

// one client for all requests: Apple wants the connection to stay open. ReadIdleTimeout notices a dead one.
var apnsClient = &http.Client{
	Transport: &http2.Transport{ReadIdleTimeout: 30 * time.Second, PingTimeout: 10 * time.Second},
	Timeout:   10 * time.Second,
}
var apnsToken = apns.GetToken

type apnsPayload struct {
	Aps apnsAps `json:"aps"`
}

type apnsAps struct {
	Alert             *apnsAlert `json:"alert,omitempty"`
	InterruptionLevel string     `json:"interruption-level,omitempty"`
	Sound             string     `json:"sound,omitempty"`

	// Live Activities
	Timestamp    int64           `json:"timestamp,omitempty"`
	Event        string          `json:"event,omitempty"`
	ContentState json.RawMessage `json:"content-state,omitempty"`
}

type apnsAlert struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Body     string `json:"body"`
}

type apnsResponse struct {
	RequestId string
	UniqueId  string
	Body      string
	Status    int
}

// sendToApns sends one message. An answer of Apple is no error, whatever its status is.
func sendToApns(target string, headers map[string]string, payload apnsPayload) (apnsResponse, error) {
	token, err := apnsToken()
	if err != nil {
		return apnsResponse{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return apnsResponse{}, fmt.Errorf("invalid push content: %w", err)
	}
	r, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return apnsResponse{}, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("apns-expiration", "0")
	r.Header.Set("apns-priority", "10")
	for key, value := range headers {
		r.Header.Set(key, value)
	}

	resp, err := apnsClient.Do(r)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // without the address, it contains the token of the device
		}
		return apnsResponse{}, fmt.Errorf("apns can't be reached: %w", err)
	}
	defer resp.Body.Close()

	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return apnsResponse{}, fmt.Errorf("reading the answer of apns failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		fmt.Printf("apns answered %d: %s\n", resp.StatusCode, answer)
	}
	return apnsResponse{
		RequestId: resp.Header.Get("apns-request-id"),
		UniqueId:  resp.Header.Get("apns-unique-id"),
		Body:      string(answer),
		Status:    resp.StatusCode,
	}, nil
}

func sendApnsAlert(baseUrl string, receiver string, alert apnsAlert, interruptionLevel string) (apnsResponse, error) {
	if interruptionLevel == "" {
		interruptionLevel = "active"
	}
	return sendToApns(baseUrl+"/3/device/"+url.PathEscape(receiver),
		map[string]string{"apns-push-type": "alert", "apns-topic": apnsTopic},
		apnsPayload{Aps: apnsAps{Alert: &alert, InterruptionLevel: interruptionLevel, Sound: "default"}})
}

func SendApnsPushNotification(receiver string, title string, subtitle string, message string, interruptionLevel string) (string, string, int, error) {
	resp, err := sendApnsAlert(apnsUrl, receiver, apnsAlert{Title: title, Subtitle: subtitle, Body: message}, interruptionLevel)
	if err != nil {
		return "", "", 0, err
	}
	if resp.Status == http.StatusGone {
		removeGoneDevice(receiver, goneSince(resp.Body))
	}
	return resp.UniqueId, resp.Body, resp.Status, nil
}

// goneSince reads from the answer 410 since when the token isn't valid anymore
func goneSince(body string) time.Time {
	var reason struct {
		Timestamp int64 `json:"timestamp"` // milliseconds
	}
	if err := json.Unmarshal([]byte(body), &reason); err != nil || reason.Timestamp == 0 {
		return time.Now()
	}
	return time.UnixMilli(reason.Timestamp)
}
