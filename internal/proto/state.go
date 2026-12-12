package proto

import (
	"slices"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// State 是公开状态（docs/engine.md）。
//
// 成员：
//   - Phase / Mode / Round：对局阶段、模式与轮次。
//   - Turn：当前回合玩家与步骤。
//   - Board：场所排列、骰目号码与射程。
//   - Players：公开的玩家信息（HP 只在公开身份或死亡后出现）。
//   - Decks：卡组余量与弃牌堆可见性。
//   - Result：终局结果，仅对局结束时非空。
type State struct {
	Phase   string               `json:"phase"`
	Mode    string               `json:"mode"`
	Round   int                  `json:"round"`
	Turn    TurnState            `json:"turn"`
	Board   BoardState           `json:"board"`
	Players []PlayerState        `json:"players"`
	Decks   map[string]DeckState `json:"decks"`
	Result  *ResultState         `json:"result"`
}

// TurnState 是当前回合的公开信息。
type TurnState struct {
	Player          string   `json:"player"`
	Step            string   `json:"step"`
	ExtraTurns      int      `json:"extra_turns"`
	ExtraTurnQueue  []string `json:"extra_turn_queue,omitempty"`
	ExtraTurnResume string   `json:"extra_turn_resume,omitempty"`
}

// BoardState 是棋盘公开信息。
type BoardState struct {
	Places []PlaceState `json:"places"`
	Ranges [][2]int     `json:"ranges"`
}

// PlaceState 是一个场所格上的场所卡与占用者。
type PlaceState struct {
	Slot    int      `json:"slot"`
	Place   string   `json:"place"`
	Name    string   `json:"name"`
	Numbers []int    `json:"numbers"`
	Players []string `json:"players"`
}

// PlayerState 是公开的玩家信息。
//
// 注意事项：HP 属于角色卡信息，只在公开身份或死亡后出现（docs/READING.md 歧义 2）；
// Damage 始终公开。Slot 为 -1 表示玩家棋子尚未落位。
type PlayerState struct {
	ID           string     `json:"id"`
	Seat         int        `json:"seat"`
	Name         string     `json:"name"`
	Alive        bool       `json:"alive"`
	Slot         int        `json:"slot"`
	Damage       int        `json:"damage"`
	Revealed     bool       `json:"revealed"`
	Role         *RoleBrief `json:"role"`
	HP           *int       `json:"hp,omitempty"`
	Equipment    []string   `json:"equipment"`
	IsJudge      bool       `json:"is_judge"`
	AttackImmune bool       `json:"attack_immune_until_move,omitempty"`
}

// RoleBrief 是公开后的角色基本信息。
type RoleBrief struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Camp string `json:"camp"`
}

// DeckState 是一副卡组的公开信息。
type DeckState struct {
	Remaining      int      `json:"remaining"`
	Discard        int      `json:"discard"`
	DiscardVisible bool     `json:"discard_visible"`
	DiscardCards   []string `json:"discard_cards,omitempty"` // 仅公开弃牌，按入堆顺序，保留同名副本
}

// ResultState 是终局结果（docs/engine.md）。
type ResultState struct {
	Reason  string        `json:"reason"`
	Winners []WinnerState `json:"winners"`
}

// WinnerState 是一名胜者。
type WinnerState struct {
	Player string `json:"player"`
	Camp   string `json:"camp"`
}

// 三副卡组的弃牌堆可见性：命莲寺卡内容不可外传（docs/READING.md）。
var discardVisible = map[model.DeckID]bool{
	model.DeckHakurei: true,
	model.DeckMoriya:  true,
	model.DeckKleinji: false,
}

// BuildState 把对局真值过滤成公开状态。
//
// 参数：
//   - g *model.Game：对局状态，只读。
//   - set *content.Set：内容集合（用于角色名与 HP）。
//   - debug bool：为 true 时输出真值（未公开角色也给出 role / hp，供本地调试，P-6）。
func BuildState(g *model.Game, set *content.Set, debug bool) State {
	if g == nil {
		return State{}
	}

	state := State{
		Phase: string(g.Phase),
		Mode:  string(g.Ruleset.Mode),
		Round: g.Round,
		Turn: TurnState{
			Player:          g.Turn.Player,
			Step:            string(g.Turn.Step),
			ExtraTurns:      g.Turn.ExtraTurns,
			ExtraTurnQueue:  append([]string(nil), g.Turn.ExtraTurnQueue...),
			ExtraTurnResume: g.Turn.ExtraTurnResume,
		},
		Board:   buildBoard(g),
		Players: buildPlayers(g, set, debug),
		Decks:   buildDecks(g),
	}
	if g.Result != nil {
		state.Result = buildResult(g.Result)
	}
	return state
}

// buildBoard 组装棋盘公开信息，并把玩家按所在场所格分组。
func buildBoard(g *model.Game) BoardState {
	occupants := make(map[int][]string, len(g.Board.Places))
	for _, p := range g.Players {
		if p == nil || !p.Alive {
			continue
		}
		occupants[p.Slot] = append(occupants[p.Slot], p.ID)
	}

	board := BoardState{
		Places: make([]PlaceState, 0, len(g.Board.Places)),
		Ranges: make([][2]int, 0, len(g.Board.Ranges)),
	}
	for slot, place := range g.Board.Places {
		players := occupants[slot]
		if players == nil {
			players = []string{}
		}
		board.Places = append(board.Places, PlaceState{
			Slot:    slot,
			Place:   string(place.ID),
			Name:    place.Name,
			Numbers: append([]int{}, place.Numbers...),
			Players: players,
		})
	}
	board.Ranges = append(board.Ranges, g.Board.Ranges[:]...)
	return board
}

// buildPlayers 组装玩家公开信息。
func buildPlayers(g *model.Game, set *content.Set, debug bool) []PlayerState {
	players := make([]PlayerState, 0, len(g.Players))
	revealAll := g.Phase == model.PhaseFinished
	for _, p := range g.Players {
		if p == nil {
			continue
		}
		state := PlayerState{
			ID:           p.ID,
			Seat:         p.Seat,
			Name:         p.Name,
			Alive:        p.Alive,
			Slot:         p.Slot,
			Damage:       p.Damage,
			Revealed:     p.Revealed || revealAll,
			Equipment:    append([]string{}, p.Equipment...),
			IsJudge:      p.IsJudge,
			AttackImmune: p.AttackImmuneUntilMove,
		}
		if state.Revealed || !p.Alive || debug {
			state.Role = roleBrief(set, p.Role)
			if hp := roleHP(set, p.Role); hp > 0 {
				state.HP = &hp
			}
		}
		players = append(players, state)
	}
	return players
}

// buildDecks 组装卡组公开信息。
func buildDecks(g *model.Game) map[string]DeckState {
	decks := make(map[string]DeckState, len(g.Decks))
	for id, deck := range g.Decks {
		if deck == nil {
			continue
		}
		state := DeckState{
			Remaining:      deck.Remaining(),
			Discard:        len(deck.Discard),
			DiscardVisible: discardVisible[id],
		}
		if state.DiscardVisible {
			state.DiscardCards = slices.Clone(deck.Discard)
		}
		decks[string(id)] = state
	}
	return decks
}

// buildResult 组装终局结果。
func buildResult(result *model.Result) *ResultState {
	winners := make([]WinnerState, 0, len(result.Winners))
	for _, w := range result.Winners {
		winners = append(winners, WinnerState{Player: w.Player, Camp: string(w.Camp)})
	}
	return &ResultState{Reason: result.Reason, Winners: winners}
}

// roleBrief 返回角色的公开摘要；角色未登记时返回 nil。
func roleBrief(set *content.Set, roleID string) *RoleBrief {
	role, ok := set.Role(roleID)
	if !ok {
		return &RoleBrief{ID: roleID}
	}
	return &RoleBrief{ID: role.ID, Name: role.Name, Camp: string(role.Camp)}
}

// roleHP 返回角色的 HP；未登记时返回 0。
func roleHP(set *content.Set, roleID string) int {
	role, ok := set.Role(roleID)
	if !ok {
		return 0
	}
	return role.HP
}
