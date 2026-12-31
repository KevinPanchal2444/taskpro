package http

import (
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// Four of the eight ways in which a camera can be held swap the sides, also the two rare ones in a mirror.
func TestSidesOfATurnedPicture(t *testing.T) {
	for turning := range 8 {
		f := fileOf(gen.ShowFileRow{Turning: int16(turning + 1), Width: new(int32(40)), Height: new(int32(30))})
		if isSwapped := *f.Width == 30 && *f.Height == 40; isSwapped != (turning+1 >= 5) {
			t.Errorf("turning %d: %d x %d", turning+1, *f.Width, *f.Height)
		}
	}
}
