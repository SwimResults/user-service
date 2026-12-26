package service

import (
	"context"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/readpref"
)

var meetingServiceUrl = os.Getenv("SR_USER_MEETING_URL")
var athleteServiceUrl = os.Getenv("SR_USER_ATHLETE_URL")

// clients for the other services, see clients.go
var mc = newMeetingClient(meetingServiceUrl)
var ac = newAthleteClient(athleteServiceUrl)

var client *mongo.Client

func Init(c *mongo.Client) {
	database := c.Database(os.Getenv("SR_USER_MONGO_DATABASE"))
	client = c

	fcmService()
	userService(database)
	widgetService(database)
	dashboardService(database)
	notificationUserService(database)
	configService(database)
	reportService(database)
}

func PingDatabase() bool {

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond*500)
	defer cancel()

	err := client.Ping(ctx, readpref.Primary())
	if err != nil {
		return false
	}

	return true
}
