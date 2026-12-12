package rng_test

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"testing"

	"touranki-core/internal/rng"
)

var _ rng.Source = (*rng.Rand)(nil)

func TestIntn_GoldenSequence(t *testing.T) {
	tests := []struct {
		name  string
		seed  int64
		n     int
		draws int
		want  []int
	}{
		{name: "seed12345_n6", seed: 12345, n: 6, draws: 10, want: []int{2, 3, 3, 0, 3, 4, 2, 2, 1, 1}},
		{name: "seed1_n10", seed: 1, n: 10, draws: 10, want: []int{5, 9, 0, 5, 1, 8, 5, 3, 0, 0}},
		{name: "seed0_n6", seed: 0, n: 6, draws: 10, want: []int{1, 0, 1, 4, 1, 0, 5, 2, 5, 2}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rng.New(tt.seed)
			got := make([]int, 0, tt.draws)
			for i := 0; i < tt.draws; i++ {
				got = append(got, r.Intn(tt.n))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Intn(%d) sequence = %v, want %v", tt.n, got, tt.want)
			}
			if calls := r.State().Calls; calls != int64(tt.draws) {
				t.Errorf("Calls = %d, want %d", calls, tt.draws)
			}
		})
	}
}

func TestDice_GoldenSequence(t *testing.T) {
	want := [][2]int{{1, 4}, {2, 1}, {4, 5}, {3, 3}, {4, 2}, {2, 1}, {1, 6}, {1, 1}}
	r := rng.New(12345)
	for i, w := range want {
		if got := r.Dice4(); got != w[0] {
			t.Fatalf("draw %d: Dice4() = %d, want %d", i, got, w[0])
		}
		if got := r.Dice6(); got != w[1] {
			t.Fatalf("draw %d: Dice6() = %d, want %d", i, got, w[1])
		}
	}
}

func TestIntn_RangeAndDefensive(t *testing.T) {
	tests := []struct {
		name string
		n    int
	}{
		{name: "n1", n: 1},
		{name: "n2", n: 2},
		{name: "n4", n: 4},
		{name: "n6", n: 6},
		{name: "n10", n: 10},
		{name: "n100", n: 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rng.New(7)
			for i := 0; i < 500; i++ {
				got := r.Intn(tt.n)
				if got < 0 || got >= tt.n {
					t.Fatalf("Intn(%d) = %d, out of range", tt.n, got)
				}
			}
		})
	}
}

func TestIntn_NonPositive(t *testing.T) {
	for _, n := range []int{0, -1, -100} {
		r := rng.New(12345)
		if got := r.Intn(n); got != 0 {
			t.Errorf("Intn(%d) = %d, want 0", n, got)
		}
		if calls := r.State().Calls; calls != 0 {
			t.Errorf("Intn(%d) consumed %d draws, want 0", n, calls)
		}
	}
}

func TestState_JSONRoundTrip(t *testing.T) {
	r := rng.New(-99)
	for i := 0; i < 7; i++ {
		r.Dice6()
	}
	state := r.State()

	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	var decoded rng.State
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	if decoded != state {
		t.Fatalf("state roundtrip = %+v, want %+v", decoded, state)
	}
}

func TestFromState_ContinuesSequence(t *testing.T) {
	seeded := rng.New(2024)
	for i := 0; i < 5; i++ {
		seeded.Intn(9)
	}

	restored, err := rng.FromState(seeded.State())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		want := seeded.Intn(9)
		if got := restored.Intn(9); got != want {
			t.Fatalf("draw %d: restored = %d, want %d", i, got, want)
		}
	}
}

func TestPrivateStreamRoundTrip(t *testing.T) {
	var key [32]byte
	for i := range key {
		key[i] = byte(i)
	}
	source, reference := rng.NewChaCha8(key), rand.NewChaCha8(key)
	for i := range 130 {
		s := source.State()
		if s.Calls != int64(i) || s.Stream == "" || s.Algorithm != "chacha8-v1" {
			t.Fatal("missing snapshot")
		}
		var err error
		source, err = rng.FromState(s)
		if err != nil || source.State() != s {
			t.Fatalf("restore %d: %v", i, err)
		}
		if source.Intn(101) != int(reference.Uint64()%101) {
			t.Fatalf("diverged at %d", i)
		}
	}
	for _, s := range []rng.State{{Algorithm: "chacha8-v2"}, {Algorithm: "chacha8-v1", Stream: "!"}, {Algorithm: "chacha8-v1", Stream: "AQID"}, {Stream: source.State().Stream}, {Calls: -1}} {
		if _, err := rng.FromState(s); err == nil {
			t.Error("corrupt state accepted")
		}
	}
}

func TestRand_SameSeedSameSequence(t *testing.T) {
	a, b := rng.New(4242), rng.New(4242)
	for i := 0; i < 50; i++ {
		if x, y := a.Dice6(), b.Dice6(); x != y {
			t.Fatalf("draw %d: %d != %d", i, x, y)
		}
	}
}

func TestShuffle_GoldenPermutation(t *testing.T) {
	deck := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	r := rng.New(2024)
	r.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })

	want := []int{9, 0, 6, 3, 4, 2, 5, 7, 8, 1}
	if !reflect.DeepEqual(deck, want) {
		t.Fatalf("shuffled deck = %v, want %v", deck, want)
	}
}

func TestShuffle_KeepsElementsAndIsStable(t *testing.T) {
	first := shuffleWithSeed(1)
	second := shuffleWithSeed(1)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("same seed produced different permutations: %v vs %v", first, second)
	}

	seen := make(map[int]bool, len(first))
	for _, v := range first {
		if seen[v] {
			t.Fatalf("element %d appears twice in %v", v, first)
		}
		seen[v] = true
	}
	if len(seen) != len(first) {
		t.Fatalf("permutation lost elements: %v", first)
	}
}

func TestShuffle_EmptyAndSingle(t *testing.T) {
	r := rng.New(1)
	r.Shuffle(0, func(i, j int) { t.Errorf("swap called for n=0: %d %d", i, j) })
	r.Shuffle(1, func(i, j int) { t.Errorf("swap called for n=1: %d %d", i, j) })
}

func shuffleWithSeed(seed int64) []int {
	deck := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19}
	r := rng.New(seed)
	r.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	return deck
}
