package ui

import (
	"testing"

	"memdoor/pkg/shared"
)

func TestTheSeatIsOnTheConnectListOnlyWhenTurnedOn(t *testing.T) {
	for _, k := range connectKinds(false) {
		if k.ID == shared.SeatID {
			t.Fatal("the seat is listed with the flag off")
		}
	}
	on := connectKinds(true)
	if len(on) != len(connectKinds(false))+1 {
		t.Fatalf("%d kinds with the seat, %d without", len(on), len(connectKinds(false)))
	}
	for i, k := range on {
		if k.ID == shared.SeatID {
			if i == 0 || on[i-1].ID != "local" || k.Base != "https://memdoor.ai/router/v1" || k.AsksModel || k.KeyVar != shared.SeatKeyVar {
				t.Fatalf("seat at %d after %q: %+v", i, on[i-1].ID, k)
			}
			return
		}
	}
	t.Fatal("the seat is not listed with the flag on")
}
