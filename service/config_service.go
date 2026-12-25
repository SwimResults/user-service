package service

import (
	"context"
	"errors"
	"github.com/swimresults/user-service/model"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"time"
)

var configCollection *mongo.Collection

func configService(database *mongo.Database) {
	configCollection = database.Collection("config")
}

func getConfigsByBsonDocument(d interface{}) ([]model.Config, error) {
	var configs []model.Config

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cursor, err := configCollection.Find(ctx, d, options.Find().SetSort(bson.D{{"_id", 1}}))
	if err != nil {
		return []model.Config{}, err
	}
	defer cursor.Close(ctx)

	for cursor.Next(ctx) {
		var config model.Config
		cursor.Decode(&config)
		configs = append(configs, config)
	}

	if err := cursor.Err(); err != nil {
		return []model.Config{}, err
	}

	return configs, nil
}

func getConfigByBsonDocument(d interface{}) (model.Config, error) {
	configs, err := getConfigsByBsonDocument(d)
	if err != nil {
		return model.Config{}, err
	}

	if len(configs) <= 0 {
		return model.Config{}, errors.New(entryNotFoundMessage)
	}

	return configs[len(configs)-1], nil // the newest
}

func GetConfigByMeeting(meeting string) (model.Config, error) {
	return getConfigByBsonDocument(bson.M{"meeting": meeting})
}

func GetConfigs() ([]model.Config, error) {
	return getConfigsByBsonDocument(bson.M{})
}

// AddConfig saves the setting of a meeting. If there is one already, it's changed, so that a meeting has only one.
func AddConfig(config model.Config) (model.Config, error) {
	return saveConfig(config.Meeting, config.Enabled, true)
}

// SetNotificationsEnabled switches the notifications of a meeting on or off
func SetNotificationsEnabled(meeting string, enabled bool) (model.Config, error) {
	return saveConfig(meeting, enabled, false)
}

func saveConfig(meeting string, enabled bool, create bool) (model.Config, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// all of them: older versions could add several for one meeting
	_, err := configCollection.UpdateMany(ctx, bson.M{"meeting": meeting}, bson.M{"$set": bson.M{"enabled": enabled}},
		options.Update().SetUpsert(create))
	if err != nil {
		return model.Config{}, err
	}

	return GetConfigByMeeting(meeting)
}
