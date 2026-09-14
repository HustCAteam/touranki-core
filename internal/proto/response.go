package proto

import (
	"encoding/json"

	"touranki-core/internal/content"
	"touranki-core/internal/model"
)

// Response 是响应信封（Core README 5.1）。
//
// 成员：
//   - Protocol / RequestID / GameID：回带请求标识。
//   - Seq：状态版本号；state 查询不改变它。
//   - OK：请求是否成功。
//   - Error：失败原因；成功时为 null。
//   - State：公开状态；失败时为 null。
//   - Views：按玩家 id 索引的自包含视图。
//   - Pending：当前阻塞等待的选择；无则为 null。
//   - Events：本次操作产生的事件增量。
type Response struct {
	Protocol  int             `json:"protocol"`
	RequestID string          `json:"request_id"`
	GameID    string          `json:"game_id"`
	Seq       int64           `json:"seq"`
	OK        bool            `json:"ok"`
	Error     *ErrorBody      `json:"error"`
	State     *State          `json:"state"`
	Views     map[string]View `json:"views"`
	Pending   *Pending        `json:"pending"`
	Events    []Event         `json:"events"`
}

// newResponse 构造一个「字段齐全的空响应」：失败时各个数据字段都显式给出空值，
// 前端与 Server 不需要处理缺字段的情况（Core README 5.1）。
func newResponse(requestID, gameID string, seq int64) Response {
	return Response{
		Protocol:  Protocol,
		RequestID: requestID,
		GameID:    gameID,
		Seq:       seq,
		OK:        false,
		Error:     nil,
		State:     nil,
		Views:     map[string]View{},
		Pending:   nil,
		Events:    []Event{},
	}
}

// Failure 构造一条失败响应（ok=false + 错误码）；data 为空值。
//
// 参数：
//   - requestID / gameID：从请求回带的标识；请求无法解析时为空串。
//   - code ErrorCode：协议错误码。
func Failure(requestID, gameID string, code ErrorCode) Response {
	response := newResponse(requestID, gameID, 0)
	response.Error = newError(code)
	return response
}

// Success 用对局状态填充一条成功响应。
//
// 参数：
//   - requestID / gameID：回带的请求标识。
//   - g *model.Game：对局状态，只读。
//   - set *content.Set：内容集合。
//   - opts ViewOptions：视角与事件裁剪选项。
func Success(requestID, gameID string, g *model.Game, set *content.Set, opts ViewOptions) Response {
	state, views, events := Build(g, set, opts)
	return Response{
		Protocol:  Protocol,
		RequestID: requestID,
		GameID:    gameID,
		Seq:       g.Seq,
		OK:        true,
		Error:     nil,
		State:     &state,
		Views:     views,
		Pending:   BuildPending(g.Pending, opts.Viewer),
		Events:    events,
	}
}

// Marshal 把响应编码成一行 JSON。
func Marshal(response Response) ([]byte, error) {
	return json.Marshal(response)
}
