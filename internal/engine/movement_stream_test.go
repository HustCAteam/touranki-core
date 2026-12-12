package engine

import (
	"errors"
	"slices"
	"testing"
	"touranki-core/internal/model"
	"touranki-core/internal/rng"
)

type moveScript struct {
	*rng.Rand
	faces []int
	pos   int
}

func (s *moveScript) Dice4() int { return 1 }
func (s *moveScript) Dice6() int { s.pos++; return s.faces[s.pos-1] }

func TestMovementStream(t *testing.T) {
	stuck := slices.Repeat([]int{1}, 20)
	for _, tc := range []struct {
		name                  string
		pendulum              bool
		rolls                 []int
		rerolls, chosen, face int
		prompt                bool
	}{
		{"seven", false, []int{6}, 0, 3, 6, true},
		{"reroll", false, []int{1, 2}, 1, 1, 2, false},
		{"exhausted", false, stuck, 20, 3, 1, true},
		{"first exhausted", true, slices.Concat(stuck, []int{2}), 20, 1, 1, true},
		{"second exhausted", true, slices.Concat([]int{2}, stuck), 20, 1, 2, true},
		{"both exhausted", true, slices.Concat(stuck, stuck), 40, 2, 1, true},
		{"both seven", true, []int{6, 6}, 0, 5, 6, true},
		{"same", true, []int{2, 2}, 0, 1, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &model.Player{ID: "p", Alive: true}
			if tc.pendulum {
				p.Equipment = []string{model.CardPendulum}
			}
			g := &model.Game{Players: []*model.Player{p}, Board: model.Board{DiceMap: map[int]int{2: 0, 3: 1}}, Turn: model.TurnState{Player: p.ID, Step: model.StepMove}, Stack: []model.Frame{{Kind: model.FrameMove, Player: p.ID}}}
			s := &moveScript{faces: tc.rolls}
			r := &runner{engine: New(Options{}), game: g, rng: s}
			if _, err := r.stepMove(); err != nil {
				t.Fatal(err)
			}
			if (g.Pending != nil) != tc.prompt {
				t.Fatalf("pending: %+v", g.Pending)
			}
			if tc.prompt {
				if slots := g.Pending.OptionByInt(); len(slots) != 5 || slices.Contains(slots, 0) {
					t.Fatalf("slots: %v", slots)
				}
				if err := r.applyChoosePlace(g.Pending, intOption(tc.chosen, "")); err != nil {
					t.Fatal(err)
				}
			}
			var rolls, rerolls int
			for _, ev := range g.Events {
				switch ev.Type {
				case model.EventDiceRolled:
					rolls++
				case model.EventReroll:
					rerolls++
				}
			}
			last := g.Events[len(g.Events)-1]
			if p.Slot != tc.chosen || last.Type != model.EventMove || last.Data.D6 != tc.face || s.pos != len(tc.rolls) || rolls != s.pos || rerolls != tc.rerolls {
				t.Fatalf("move=%+v rolls=%d rerolls=%d", last, rolls, rerolls)
			}
		})
	}
	r := &runner{engine: New(Options{}), game: &model.Game{}, rng: &moveScript{faces: []int{3}}}
	if _, err := r.rollDestination(&model.Player{}); !errors.Is(err, ErrIllegalAction) {
		t.Errorf("unmapped: %v", err)
	}
}
