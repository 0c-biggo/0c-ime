package session

import "github.com/0c-biggo/0c-ime/core/proto"

func mixedType(s *Session, keys string) proto.Snapshot {
	var snap proto.Snapshot
	for _, k := range keys {
		snap = key(s, string(k))
	}
	return snap
}
