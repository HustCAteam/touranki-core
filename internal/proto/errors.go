// Package proto 实现 Core 的 JSON 协议：请求 / 响应 DTO、编解码与校验、错误码映射、视角过滤。
//
// 本包是 model.Game 通向外部世界的唯一出口（J-2 / J-3）：所有对外字段都在这里定义，
// 真值只经 view.go 过滤后输出。协议真源是 touranki-core/docs/engine.md。
package proto

import "errors"

// Protocol 是当前协议版本，写入每条请求与响应（docs/engine.md）。
const Protocol = 1

// ErrorCode 是协议错误码（docs/engine.md）。
type ErrorCode string

// 错误码取值。
const (
	CodeBadRequest    ErrorCode = "BAD_REQUEST"    // JSON / 信封不合法、缺字段
	CodeUnknownGame   ErrorCode = "UNKNOWN_GAME"   // game_id 不存在
	CodeGameFinished  ErrorCode = "GAME_FINISHED"  // 对局已结束（仅变更类操作）
	CodeNotYourTurn   ErrorCode = "NOT_YOUR_TURN"  // 不是该玩家的操作窗口
	CodeIllegalAction ErrorCode = "ILLEGAL_ACTION" // 时机或参数不合法
	CodeNoPending     ErrorCode = "NO_PENDING"     // 当前没有等待中的选择
	CodeWrongPrompt   ErrorCode = "WRONG_PROMPT"   // prompt_id 不匹配
	CodeInvalidOption ErrorCode = "INVALID_OPTION" // 取值不在 options 中
	CodeInternal      ErrorCode = "INTERNAL"       // Core 内部错误
)

// errorMessages 是各错误码对外的固定文案。
//
// 注意事项：E-5 要求不把内部错误细节返回给玩家，因此文案固定，细节只进日志。
var errorMessages = map[ErrorCode]string{
	CodeBadRequest:    "malformed request",
	CodeUnknownGame:   "unknown game",
	CodeGameFinished:  "game already finished",
	CodeNotYourTurn:   "not your turn",
	CodeIllegalAction: "illegal action",
	CodeNoPending:     "no pending prompt",
	CodeWrongPrompt:   "wrong prompt id",
	CodeInvalidOption: "invalid option",
	CodeInternal:      "internal error",
}

// BadRequest 表示请求在进入引擎之前就被拒绝（信封 / 字段不合法）。
var BadRequest = errors.New("proto: bad request")

// ErrorBody 是响应中的 error 字段（docs/engine.md）。
type ErrorBody struct {
	Code    ErrorCode         `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details"`
}

// newError 构造错误体；文案取错误码对应的固定文本，details 为空对象。
func newError(code ErrorCode) *ErrorBody {
	return &ErrorBody{
		Code:    code,
		Message: errorMessages[code],
		Details: map[string]string{},
	}
}
