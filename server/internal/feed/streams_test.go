package feed

import (
	"testing"

	"github.com/google/uuid"
)

// Somebody closes a tab: the others in the workspace go on hearing.
func TestClosingOneStreamKeepsTheOthers(t *testing.T) {
	streams, workspace := NewStreams(nil), uuid.New()
	closed, left := streams.add(workspace, uuid.New()), streams.add(workspace, uuid.New())
	streams.remove(workspace, closed)
	streams.Wake(workspace, 7)
	select {
	case <-left.signal:
	default:
		t.Error("the other stream was not told")
	}
}
