// Package rng 提供可注入、可序列化、算法冻结的随机源：骰子与洗牌都经由这里。
package rng

import (
	"encoding/base64"
	"errors"
	"math"
	"math/rand/v2"
)

const chaCha8 = "chacha8-v1"

// splitmix64 的固定常量；算法冻结后不得改动。
const (
	increment uint64 = 0x9E3779B97F4A7C15 // 每次输出前累加的黄金比例倒数
	mul1      uint64 = 0xBF58476D1CE4E5B9 // 混合函数第一级乘子
	mul2      uint64 = 0x94D049BB133111EB // 混合函数第二级乘子
)

// Source 是随机源的抽象；依赖方只使用 Intn，测试可注入脚本化序列。
type Source interface {
	// Intn 返回 [0, n) 内的均匀随机整数；n <= 0 时返回 0。
	Intn(n int) int
}

// State 只用于私有存档。空算法表示旧版 SplitMix64。
// 注意事项：Calls 统计的是「已消耗的原始 64 位输出个数」，一次 Intn 因拒绝采样可能消耗多个。
type State struct {
	Seed      int64  `json:"seed"`  // 种子
	Calls     int64  `json:"calls"` // 已消耗的原始输出个数
	Algorithm string `json:"algorithm,omitempty"`
	Stream    string `json:"stream,omitempty"`
}

// Rand 对显式种子使用冻结的 SplitMix64；私密局只从 ChaCha8 读取 Uint64。
type Rand struct {
	state  State
	stream *rand.ChaCha8
	dirty  bool
}

// New 由种子构造随机源，抽取次数从 0 开始。
func New(seed int64) *Rand {
	return &Rand{state: State{Seed: seed}}
}

// NewChaCha8 用边界层提供的熵初始化一局私密随机流。
func NewChaCha8(key [32]byte) *Rand {
	return &Rand{state: State{Algorithm: chaCha8}, stream: rand.NewChaCha8(key), dirty: true}
}

var errInvalidState = errors.New("rng: invalid or unsupported state")

// FromState 由存档恢复，不把损坏的私密流当作显式零种子。
func FromState(state State) (*Rand, error) {
	if state.Calls < 0 {
		return nil, errInvalidState
	}
	r := &Rand{state: state}
	switch state.Algorithm {
	case "":
		if state.Stream != "" {
			return nil, errInvalidState
		}
	case chaCha8:
		buf, err := base64.StdEncoding.Strict().DecodeString(state.Stream)
		r.stream = new(rand.ChaCha8)
		if err != nil || state.Seed != 0 || r.stream.UnmarshalBinary(buf) != nil {
			return nil, errInvalidState
		}
	default:
		return nil, errInvalidState
	}
	return r, nil
}

// State 仅在随机流推进后重新编码快照。
func (r *Rand) State() State {
	if r.dirty {
		data, err := r.stream.MarshalBinary()
		if err != nil {
			panic("rng: cannot serialize ChaCha8")
		}
		r.state.Stream = base64.StdEncoding.EncodeToString(data)
		r.dirty = false
	}
	return r.state
}

// next 消耗一次原始输出并推进抽取计数。
func (r *Rand) next() uint64 {
	r.state.Calls++
	if r.stream != nil {
		r.dirty = true
		return r.stream.Uint64()
	}
	return mix64(uint64(r.state.Seed) + uint64(r.state.Calls)*increment)
}

// mix64 是 splitmix64 的位混合函数。
func mix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * mul1
	z = (z ^ (z >> 27)) * mul2
	return z ^ (z >> 31)
}

// Intn 返回 [0, n) 内的均匀随机整数；n <= 0 时返回 0 且不消耗抽取次数。
// 实现用拒绝采样消除模偏置：落在 2^64 无法被 n 整除的尾部区间的样本会被丢弃重取。
func (r *Rand) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	un := uint64(n)
	limit := math.MaxUint64 - math.MaxUint64%un
	for {
		v := r.next()
		if v < limit {
			return int(v % un)
		}
	}
}

// Dice4 掷一颗四面骰，返回 1..4；结果由调用方记入事件（R-3）。
func (r *Rand) Dice4() int {
	return r.Intn(4) + 1
}

// Dice6 掷一颗六面骰，返回 1..6；结果由调用方记入事件（R-3）。
func (r *Rand) Dice6() int {
	return r.Intn(6) + 1
}

// Shuffle 用 Fisher-Yates 打乱长度为 n 的序列，元素交换由调用方提供的 swap 完成。
// 注意事项：同一 (Seed, Calls) 下的排列完全一致，调用方无需另行记录交换过程。
func (r *Rand) Shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		j := r.Intn(i + 1)
		swap(i, j)
	}
}
