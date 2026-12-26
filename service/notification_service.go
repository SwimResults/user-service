package service

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/swimresults/user-service/dto"
	"github.com/swimresults/user-service/model"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

// maxParallelPushes limits how many devices are notified at the same time
const maxParallelPushes = 50

func SendTestPushNotification(receiver string) error {
	resp, err := sendApnsAlert(apnsSandboxUrl, receiver, apnsAlert{
		Title:    "27. IESC 2024",
		Subtitle: "50m Brust männlich",
		Body:     "Start in 15 Minuten um ca. 14:34, Lauf 5, Bahn 1",
	}, "")
	if err != nil {
		return err
	}
	if resp.Status != http.StatusOK {
		return fmt.Errorf("apns answered %d: %s", resp.Status, resp.Body)
	}
	return nil
}

func SendPushNotificationForMeetingAndAthletes(meetingId string, athleteIds []primitive.ObjectID, request dto.MeetingNotificationRequestDto) (int, int, int, error) {
	config, err := GetConfigByMeeting(meetingId)
	if err != nil {
		return 0, 0, 0, err
	}

	if config.Enabled == false {
		fmt.Printf("notifications are diabled for %s\n", meetingId)
		return 0, 0, 0, errors.New("notifications are disabled for " + meetingId)
	}

	meeting, err := GetMeetingById(meetingId)
	if err != nil {
		return 0, 0, 0, err
	}

	athleteIds = append(athleteIds, primitive.NewObjectID())
	athleteIds = append(athleteIds, primitive.NewObjectID())

	var users []model.User
	var err1 error
	if request.MessageType == "athlete" {
		users, err1 = GetUsersByIsMe(athleteIds)
	} else if request.MessageType == "favourites" {
		users, err1 = GetUsersByIsFollower(athleteIds)
	} else {
		users, err1 = GetUsersByIsFollowerOrMe(athleteIds)
	}

	if err1 != nil {
		return 0, 0, 0, err1
	}

	byId := map[primitive.ObjectID]model.User{}
	var userIds []primitive.ObjectID
	userIds = append(userIds, primitive.NewObjectID())
	userIds = append(userIds, primitive.NewObjectID())
	for _, user := range users {
		userIds = append(userIds, user.Identifier)
		byId[user.Identifier] = user
	}

	notificationUsers, err := GetNotificationUsersByUserIds(userIds)
	if err != nil {
		return 0, 0, 0, err
	}

	var wg sync.WaitGroup
	var success atomic.Int32
	slots := make(chan struct{}, maxParallelPushes)
	for _, user := range notificationUsers {
		if !user.HasSetting(request.MessageType) {
			continue
		}
		if request.MessageType == "result" && !wantsResultOf(byId[user.UserId], user.Settings, athleteIds) {
			continue
		}

		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			_, _, code, err := SendPushNotification(user.PushService, user.Device.SystemName, user.Token, meeting.Series.NameMedium, request.Subtitle, request.Message, request.InterruptionLevel)
			if err != nil {
				fmt.Printf("push notification failed: %v\n", err)
			} else if code == http.StatusOK {
				success.Add(1)
			}
		}()
	}

	wg.Wait() // Wait for all goroutines to finish

	fmt.Printf("notified %d users with %d/%d devices\n", len(users), success.Load(), len(notificationUsers))
	return len(users), len(notificationUsers), int(success.Load()), nil
}

// wantsResultOf: results of the own athlete and of favourites depend on their own settings as well
func wantsResultOf(user model.User, settings model.NotificationSettings, athleteIds []primitive.ObjectID) bool {
	if settings.Athlete && user.OwnAthleteId != nil && slices.Contains(athleteIds, *user.OwnAthleteId) {
		return true
	}
	return settings.Favourites && slices.ContainsFunc(user.Following, func(f model.FollowingAthlete) bool {
		return slices.Contains(athleteIds, f.AthleteId)
	})
}

func SendPushNotificationForMeeting(meetingId string, request dto.MeetingNotificationRequestDto) (int, int, int, error) {
	athletes, err := ac.GetAthletesByMeeting(meetingId)
	if err != nil {
		return 0, 0, 0, err
	}

	var athleteIds []primitive.ObjectID
	for _, athlete := range athletes {
		athleteIds = append(athleteIds, athlete.Identifier)
	}

	return SendPushNotificationForMeetingAndAthletes(meetingId, athleteIds, request)
}

func SendPushNotification(service string, systemName string, receiver string, title string, subtitle string, message string, interruptionLevel string) (string, string, int, error) {
	switch service {
	case "FCM":
		return SendFcmPushNotification(receiver, title, subtitle, message, interruptionLevel)
	default:
		switch systemName {
		case "iOS":
			return SendApnsPushNotification(receiver, title, subtitle, message, interruptionLevel)
		case "Android":
			return SendFcmPushNotification(receiver, title, subtitle, message, interruptionLevel)
		default:
			return "", "", 0, errors.New("unknown token origin: " + service)
		}
	}
}
