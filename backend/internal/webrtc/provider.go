package webrtc

import (
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
)

type LiveKitProvider struct {
	apiKey, apiSecret, serverURL string
}

func NewLiveKitProvider(apiKey, apiSecret, serverURL string) *LiveKitProvider {
	return &LiveKitProvider{apiKey: apiKey, apiSecret: apiSecret, serverURL: serverURL}
}

func (p *LiveKitProvider) Token(roomName, identity, displayName string, canShareScreen bool) (string, string, error) {
	publish, subscribe := true, true
	grant := &auth.VideoGrant{
		RoomJoin:     true,
		Room:         roomName,
		CanPublish:   &publish,
		CanSubscribe: &subscribe,
	}
	sources := []livekit.TrackSource{livekit.TrackSource_CAMERA, livekit.TrackSource_MICROPHONE}
	if canShareScreen {
		sources = append(sources, livekit.TrackSource_SCREEN_SHARE, livekit.TrackSource_SCREEN_SHARE_AUDIO)
	}
	grant.SetCanPublishSources(sources)

	token, err := auth.NewAccessToken(p.apiKey, p.apiSecret).
		SetIdentity(identity).
		SetName(displayName).
		SetValidFor(4 * time.Hour).
		SetVideoGrant(grant).ToJWT()
	if err != nil {
		return "", "", err
	}
	return token, p.serverURL, nil
}
