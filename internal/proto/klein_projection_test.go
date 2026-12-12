package proto_test

import (
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

func TestKleinProjectionByDeliveryAndBatchOffset(t *testing.T) {
	g, set := buildGame(t, 105)
	const card = "kleinji_a1"
	declaration := func(giver, receiver, direction string) model.Event {
		return model.Event{Seq: 12, Type: model.EventKleinResolved, Visibility: model.VisibilityPublic, Data: model.EventData{By: giver, Player: receiver, Direction: direction, CardID: card}}
	}
	g.Events = []model.Event{
		{Seq: 11, Type: model.EventKleinDrawn, Visibility: model.VisibilityPrivate, To: []string{"p-1"}},
		{Seq: 12, Type: model.EventKleinGiven, Visibility: model.VisibilityPrivate, To: []string{"p-1", "p-2"}},
		declaration("p-1", "p-2", "nothing"), declaration("p-2", "p-3", "obey"),
	}
	_, views, batch := proto.Build(g, set, proto.ViewOptions{SinceSeq: 11})
	if len(batch) != 3 {
		t.Fatalf("wrong tail: %+v", batch)
	}
	for i, dir := range []string{"nothing", "obey"} {
		e := batch[i+1]
		if e.Data.CardID != "" || e.Data.By != "" || e.Data.Direction != dir || e.Data.Player != g.Events[i+2].Data.Player {
			t.Fatalf("wrong public declaration: %+v", e)
		}
	}
	for viewer, want := range map[string][2]string{"p-1": {card, ""}, "p-2": {card, card}, "p-3": {"", card}, "observer": {}} {
		_, single, events := proto.Build(g, set, proto.ViewOptions{Viewer: viewer, SinceSeq: 11})
		if len(single[viewer].EventOverrides) != 0 {
			t.Fatalf("%s received overrides in single view", viewer)
		}
		count := 0
		for _, event := range events {
			if event.Type != string(model.EventKleinResolved) {
				continue
			}
			if count >= len(want) || event.Data.CardID != want[count] || event.Data.Direction != batch[count+1].Data.Direction {
				t.Fatalf("%s wrong event: %+v", viewer, event)
			}
			count++
		}
		if count != 2 {
			t.Fatalf("%s got %d declarations", viewer, count)
		}
		overrides := views[viewer].EventOverrides
		n := 0
		for i, id := range want {
			if id == "" {
				continue
			}
			n++
			e := overrides[i+1]
			if e.Data.CardID != id || e.Data.Direction != batch[i+1].Data.Direction || e.Data.Player != batch[i+1].Data.Player || e.Seq != 12 {
				t.Fatalf("%s wrong override %d: %+v", viewer, i+1, e)
			}
		}
		if len(overrides) != n {
			t.Fatalf("%s unexpected overrides: %+v", viewer, overrides)
		}
	}
}
