package tourankicore

import (
	"touranki-core/internal/bot"
	"touranki-core/internal/proto"
)

// DecisionView 只接受某一席可见的投影和同一版本的合法操作。
type DecisionView = bot.DecisionView
type DecisionMemory = bot.Memory
type DecisionState = proto.State
type DecisionPrivate = proto.Private
type DecisionPending = proto.Pending
type DecisionRuleset = proto.RulesetDTO
type AutomationMode = bot.AutomationMode

const (
	Competitive  = bot.Competitive
	Conservative = bot.Conservative
)

// BotPolicy 是无对局状态的策略；Rank 返回原合法动作数组的下标。
type BotPolicy = bot.Policy

func NewBotPolicy() *BotPolicy { return bot.NewPolicy() }
