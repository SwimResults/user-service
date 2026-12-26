package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

func SendPushMeetingBroadcast(meetingId string, content string) (string, string, string, int, error) {
	meeting, err := GetMeetingById(meetingId)
	if err != nil {
		return "", "", "", 0, err
	}

	if meeting.Data.PushNotificationChannel == "" {
		fmt.Printf("push notification channel not set for meeting: '%s'\n", meetingId)
		return "", "", "", 0, errors.New("meeting notification channel not set")
	}

	return SendPushBroadcast(meeting.Data.PushNotificationChannel, content)
}

// SendPushBroadcast updates the Live Activities of a channel; content is the JSON of their new state
func SendPushBroadcast(channel string, content string) (string, string, string, int, error) {
	if content == "" {
		return "", "", "", 0, errors.New("no content given")
	}
	resp, err := sendToApns(apnsUrl+"/4/broadcasts/apps/"+apnsTopic,
		map[string]string{"apns-push-type": "liveactivity", "apns-channel-id": channel},
		apnsPayload{Aps: apnsAps{Timestamp: time.Now().Unix(), Event: "update", ContentState: json.RawMessage(content)}})
	if err != nil {
		return "", "", "", 0, err
	}
	return resp.RequestId, resp.UniqueId, resp.Body, resp.Status, nil
}
