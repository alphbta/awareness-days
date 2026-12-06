package room

type VideoProvider interface {
	Token(roomName, identity, displayName string, canShareScreen bool) (token, serverURL string, err error)
}
