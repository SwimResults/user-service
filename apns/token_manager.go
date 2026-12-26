package apns

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/swimresults/user-service/model"
)

var token Token

// GetToken returns the token for Apple's push service. It's renewed before it expires.
func GetToken() (string, error) {
	return token.GenerateIfExpired()
}

func Init() {
	authKey, err := AuthKeyFromFile("config/apns/AuthKey.p8")
	if err != nil {
		fmt.Printf("failed reading the apns key, no push notifications for iOS: %v\n", err)
	}

	dat, err := os.ReadFile("config/apns/token_config.json")
	if err != nil {
		println(err.Error())
		return
	}

	var tokenConfig model.ApnsTokenConfig
	if err = json.Unmarshal(dat, &tokenConfig); err != nil {
		println(err.Error())
		return
	}
	fmt.Printf("set token config to key: '%s'; team: '%s'\n", tokenConfig.KeyId, tokenConfig.TeamId)

	token.Lock()
	defer token.Unlock()
	token.AuthKey, token.KeyID, token.TeamID = authKey, tokenConfig.KeyId, tokenConfig.TeamId
	token.IssuedAt, token.Bearer = 0, ""
}
