package service

import (
	"fmt"
	"sync"
	"time"

	meetingModel "github.com/swimresults/swimresults-api/go/meetingapi"
)

// meetings change while the service is running, e.g. they get a push channel
const meetingCacheTime = time.Minute

type cachedMeeting struct {
	meeting  meetingModel.Meeting
	loadedAt time.Time
}

var meetings = map[string]cachedMeeting{}
var meetingsLock sync.Mutex

// GetMeetingById returns a meeting that was loaded within the last minute. If meeting-service doesn't answer, the last
// known one is used.
func GetMeetingById(id string) (*meetingModel.Meeting, error) {
	meetingsLock.Lock()
	cached, known := meetings[id]
	meetingsLock.Unlock()
	if known && time.Since(cached.loadedAt) < meetingCacheTime {
		return &cached.meeting, nil
	}

	meeting, err := mc.GetMeetingById(id)
	if err != nil {
		if known {
			fmt.Printf("using the last known data of meeting %s: %v\n", id, err)
			return &cached.meeting, nil
		}
		return nil, err
	}

	meetingsLock.Lock()
	meetings[id] = cachedMeeting{*meeting, time.Now()}
	meetingsLock.Unlock()
	return meeting, nil
}
