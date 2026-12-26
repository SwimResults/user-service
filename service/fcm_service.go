package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"
)

var app *firebase.App

func fcmService() {
	opt := option.WithCredentialsFile("config/fcm/private_key.json")

	var err error
	app, err = firebase.NewApp(context.Background(), nil, opt)

	if err != nil {
		fmt.Printf("failed to initialize fcm, no push notifications for Android: %v\n", err)
	}

}

func SendFcmPushNotification(receiver string, title string, subtitle string, body string, interruptionLevel string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if app == nil {
		return "", "", 0, errors.New("fcm is not configured")
	}
	fcmClient, err := app.Messaging(ctx)
	if err != nil {
		return "", "", 0, err
	}

	message := &messaging.Message{
		Notification: &messaging.Notification{
			Title: title,
			Body:  subtitle + ": " + body,
		},
		Data: map[string]string{
			"interruptionLevel": interruptionLevel,
			"subtitle":          subtitle,
		},
		Token: receiver, // The FCM token retrieved from the Android device
	}

	response, err := fcmClient.Send(ctx, message)
	if err != nil {
		if messaging.IsUnregistered(err) {
			removeGoneDevice(receiver, time.Now())
		}
		return "", "", 0, err
	}

	return response, "", http.StatusOK, nil
}
