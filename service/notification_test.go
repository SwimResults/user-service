package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/swimresults/user-service/dto"
	"github.com/swimresults/user-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/net/http2"
)

// startTestDatabase uses an empty database for the test. Needs SR_TEST_MONGO_URI, the CI sets it.
func startTestDatabase(t *testing.T) {
	t.Helper()
	uri := os.Getenv("SR_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("SR_TEST_MONGO_URI not set")
	}
	ctx := context.Background()
	c, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := c.Database("user_service_test")
	_ = db.Drop(ctx)
	t.Cleanup(func() {
		_ = db.Drop(ctx)
		_ = c.Disconnect(ctx)
		collection, configCollection, notificationUserCollection = nil, nil, nil
	})
	userService(db)
	configService(db)
	notificationUserService(db)
}

// fakeApns answers like Apple's push service: the status and body are chosen by the token of the device
func fakeApns(t *testing.T, answer func(token string) (int, string)) *[]map[string]any {
	t.Helper()
	var lock sync.Mutex
	received := &[]map[string]any{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var message map[string]any
		if err := json.Unmarshal(body, &message); err != nil {
			t.Errorf("invalid JSON: %v\n%s", err, body)
		}
		if r.ProtoMajor != 2 || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("apns-push-type") == "" {
			t.Errorf("request: %s %v", r.Proto, r.Header)
		}
		lock.Lock()
		*received = append(*received, message)
		lock.Unlock()
		status, text := answer(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	useApns(t, srv.URL, &http.Client{Timeout: 10 * time.Second, Transport: &http2.Transport{
		TLSClientConfig: &tls.Config{RootCAs: srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs},
	}})
	t.Cleanup(srv.Close)
	return received
}

func useApns(t *testing.T, url string, client *http.Client) {
	oldUrl, oldClient, oldToken := apnsUrl, apnsClient, apnsToken
	t.Cleanup(func() { apnsUrl, apnsClient, apnsToken = oldUrl, oldClient, oldToken })
	apnsUrl, apnsClient = url, client
	apnsToken = func() (string, error) { return "test", nil }
}

func useMeetings(t *testing.T, handler http.HandlerFunc) {
	srv := httptest.NewServer(handler)
	old := mc
	mc = newMeetingClient(srv.URL)
	meetings = map[string]cachedMeeting{}
	t.Cleanup(func() { srv.Close(); mc = old; meetings = map[string]cachedMeeting{} })
}

func TestAppleCannotBeReached(t *testing.T) {
	useApns(t, "https://127.0.0.1:1", apnsClient)
	_, _, _, err := SendApnsPushNotification("secret-device", "a", "b", "c", "")
	if err == nil || strings.Contains(err.Error(), "secret-device") {
		t.Errorf("push: %v", err)
	}
	if _, _, _, _, err := SendPushBroadcast("channel", `{"a":1}`); err == nil {
		t.Error("broadcast: want an error")
	}
	apnsToken = func() (string, error) { return "", errors.New("no key") }
	if _, _, _, err := SendApnsPushNotification("d", "a", "b", "c", ""); err == nil {
		t.Error("without key: want an error")
	}
}

func TestGoogleIsNotConfigured(t *testing.T) {
	old := app
	app = nil
	defer func() { app = old }()
	if _, _, _, err := SendFcmPushNotification("d", "a", "b", "c", ""); err == nil {
		t.Error("want an error")
	}
}

func TestPushText(t *testing.T) {
	received := fakeApns(t, func(string) (int, string) { return 200, "" })
	text := `Finale "A" \ B` + "\nzweite Zeile ü"
	if _, _, code, err := SendApnsPushNotification("d", text, "", text, ""); err != nil || code != 200 {
		t.Fatalf("%d %v", code, err)
	}
	aps := (*received)[0]["aps"].(map[string]any)
	alert := aps["alert"].(map[string]any)
	if alert["title"] != text || alert["body"] != text || alert["subtitle"] != "" || aps["interruption-level"] != "active" || aps["sound"] != "default" {
		t.Errorf("message: %v", aps)
	}

	if _, _, _, code, err := SendPushBroadcast("channel", `{"heat": {"number": 3}}`); err != nil || code != 200 {
		t.Fatalf("%d %v", code, err)
	}
	aps = (*received)[1]["aps"].(map[string]any)
	state, _ := aps["content-state"].(map[string]any)
	if aps["event"] != "update" || aps["timestamp"].(float64) < 1e9 || state["heat"].(map[string]any)["number"] != 3.0 || aps["alert"] != nil || aps["sound"] != nil {
		t.Errorf("broadcast: %v", aps)
	}
	for _, content := range []string{"", "{broken"} {
		if _, _, _, _, err := SendPushBroadcast("channel", content); err == nil {
			t.Errorf("content %q: want an error", content)
		}
	}
}

func TestSettingsOfMeeting(t *testing.T) {
	startTestDatabase(t)
	enabled := func(want bool) {
		t.Helper()
		if config, err := GetConfigByMeeting("T"); err != nil || config.Enabled != want {
			t.Errorf("%+v, %v; want %t", config, err, want)
		}
	}
	if _, err := SetNotificationsEnabled("T", true); err == nil {
		t.Error("meeting without setting: want an error")
	}
	if config, err := AddConfig(model.Config{Meeting: "T", Enabled: true}); err != nil || !config.Enabled || config.Meeting != "T" {
		t.Fatalf("%+v, %v", config, err)
	}
	enabled(true)
	if config, err := SetNotificationsEnabled("T", false); err != nil || config.Enabled {
		t.Errorf("%+v, %v", config, err)
	}
	enabled(false)

	// two settings for one meeting, from an older version: both are changed, and none is added
	if _, err := configCollection.InsertOne(context.Background(), model.Config{Identifier: primitive.NewObjectIDFromTimestamp(time.Now().Add(time.Minute)), Meeting: "T", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	enabled(true) // the newest counts, as before
	if _, err := AddConfig(model.Config{Meeting: "T"}); err != nil {
		t.Fatal(err)
	}
	enabled(false)
	if configs, err := GetConfigs(); err != nil || len(configs) != 2 || configs[0].Enabled || configs[1].Enabled {
		t.Errorf("%+v, %v", configs, err)
	}
}

func TestMeetingIsLoadedAgain(t *testing.T) {
	channel, status := "", 200
	useMeetings(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"meet_id":"T","data":{"push_notification_channel":"`+channel+`"}}`)
	})
	want := func(want string) {
		t.Helper()
		if m, err := GetMeetingById("T"); err != nil || m.Data.PushNotificationChannel != want {
			t.Errorf("%+v, %v; want %q", m, err, want)
		}
	}
	aMinuteLater := func() {
		c := meetings["T"]
		c.loadedAt = c.loadedAt.Add(-meetingCacheTime)
		meetings["T"] = c
	}
	want("")
	channel = "new"
	want("") // still the cached one
	aMinuteLater()
	want("new")
	aMinuteLater()
	status = 500
	want("new") // the last known one
}

func TestNotifyDevices(t *testing.T) {
	startTestDatabase(t)
	useMeetings(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"meet_id":"T","series":{"name_medium":"Testcup"}}`)
	})
	registered := time.Now().Add(-time.Hour)
	gone := func(at time.Time) string {
		return `{"reason":"Unregistered","timestamp":` + strconv.FormatInt(at.UnixMilli(), 10) + `}`
	}
	received := fakeApns(t, func(token string) (int, string) {
		switch token {
		case "gone":
			return 410, gone(registered.Add(time.Minute))
		case "registered-again":
			return 410, gone(registered.Add(-time.Minute))
		case "bad":
			return 400, `{"reason":"BadDeviceToken"}`
		}
		return 200, ""
	})

	athlete := primitive.NewObjectID()
	user, err := AddUser(model.User{KeycloakId: "k", OwnAthleteId: &athlete})
	if err != nil {
		t.Fatal(err)
	}
	tokens := []string{"gone", "registered-again", "bad"}
	for i := 0; i < 120; i++ {
		tokens = append(tokens, "ok"+strconv.Itoa(i))
	}
	for _, token := range append(tokens, "off") {
		_, err := AddNotificationUser(model.NotificationUser{UserId: user.Identifier, Token: token, PushService: "APNS", UpdatedAt: registered,
			Device: model.Device{SystemName: "iOS"}, Settings: model.NotificationSettings{Athlete: token != "off"}})
		if err != nil {
			t.Fatal(err)
		}
	}

	send := func() (int, int, int, error) {
		return SendPushNotificationForMeetingAndAthletes("T", []primitive.ObjectID{athlete}, dto.MeetingNotificationRequestDto{Message: "m", MessageType: "athlete"})
	}
	if _, _, _, err := send(); err == nil {
		t.Error("without setting: want an error")
	}
	if _, err := AddConfig(model.Config{Meeting: "T"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := send(); err == nil || len(*received) != 0 {
		t.Errorf("switched off: %v, %d messages", err, len(*received))
	}
	if _, err := SetNotificationsEnabled("T", true); err != nil {
		t.Fatal(err)
	}
	users, devices, success, err := send()
	if err != nil || users != 1 || devices != 124 || success != 120 || len(*received) != 123 {
		t.Errorf("%d users, %d devices, %d delivered, %d messages, %v", users, devices, success, len(*received), err)
	}

	for token, want := range map[string]bool{"gone": false, "registered-again": true, "bad": true, "ok1": true, "off": true} {
		if _, err := GetNotificationUserByToken(token); (err == nil) != want {
			t.Errorf("device %s: %v, should exist: %t", token, err, want)
		}
	}
}

func TestNotifyAboutResult(t *testing.T) {
	startTestDatabase(t)
	useMeetings(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"meet_id":"T","series":{"name_medium":"Testcup"}}`)
	})
	var lock sync.Mutex
	got := map[string]int{}
	fakeApns(t, func(token string) (int, string) {
		lock.Lock()
		defer lock.Unlock()
		got[token]++
		return 200, ""
	})
	if _, err := AddConfig(model.Config{Meeting: "T", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	athlete, other := primitive.NewObjectID(), primitive.NewObjectID()
	follow := []model.FollowingAthlete{{AthleteId: other}, {AthleteId: athlete}}
	all := model.NotificationSettings{Athlete: true, Favourites: true, Results: true}
	want := map[string]int{}
	for token, c := range map[string]struct {
		user     model.User
		settings model.NotificationSettings
		want     int
	}{
		"own":            {model.User{OwnAthleteId: &athlete}, all, 1},
		"favourite":      {model.User{Following: follow}, all, 1},
		"both":           {model.User{OwnAthleteId: &athlete, Following: follow}, all, 1},
		"somebody-else":  {model.User{OwnAthleteId: &other}, all, 0},
		"old-app":        {model.User{OwnAthleteId: &athlete}, model.NotificationSettings{Athlete: true, Favourites: true}, 0},
		"no-favourites":  {model.User{Following: follow}, model.NotificationSettings{Athlete: true, Results: true}, 0},
		"only-favourite": {model.User{OwnAthleteId: &athlete}, model.NotificationSettings{Favourites: true, Results: true}, 0},
	} {
		c.user.KeycloakId = token
		user, err := AddUser(c.user)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := AddNotificationUser(model.NotificationUser{UserId: user.Identifier, Token: token, PushService: "APNS",
			Device: model.Device{SystemName: "iOS"}, Settings: c.settings}); err != nil {
			t.Fatal(err)
		}
		if c.want > 0 {
			want[token] = c.want
		}
	}

	if _, _, _, err := SendPushNotificationForMeetingAndAthletes("T", []primitive.ObjectID{athlete}, dto.MeetingNotificationRequestDto{Message: "m", MessageType: "result"}); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("notified %v, want %v", got, want)
	}
}
