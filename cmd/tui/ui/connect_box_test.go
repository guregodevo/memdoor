package ui

import (
	"testing"

	"memdoor/pkg/shared"
)

func TestTheBoxIsOnTheConnectListOnlyWhenTurnedOn(t *testing.T) {
	for _, k := range connectKinds(false) {
		if k.ID == shared.BoxID {
			t.Fatal("the box is listed with the flag off")
		}
	}
	on := connectKinds(true)
	if len(on) != len(connectKinds(false))+1 {
		t.Fatalf("%d kinds with the box, %d without", len(on), len(connectKinds(false)))
	}
	for i, k := range on {
		if k.ID == shared.BoxID {
			if i == 0 || on[i-1].ID != "local" || k.Base != "https://memdoor.ai/router/v1" || k.AsksModel || k.KeyVar != shared.BoxKeyVar {
				t.Fatalf("box at %d after %q: %+v", i, on[i-1].ID, k)
			}
			return
		}
	}
	t.Fatal("the box is not listed with the flag on")
}
