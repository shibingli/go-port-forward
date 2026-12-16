package models

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// TestNewIDFormat verifies generated IDs are canonical ULIDs.
// TestNewIDFormat 验证生成的 ID 是规范 ULID。
func TestNewIDFormat(t *testing.T) {
	for i := 0; i < 32; i++ {
		id := NewID()
		if len(id) != ulidLength {
			t.Fatalf("NewID() length = %d, want %d", len(id), ulidLength)
		}
		if !ValidID(id) {
			t.Fatalf("NewID() = %q, want a valid ULID", id)
		}
		for j := 0; j < ulidTimeChars; j++ {
			if id[j] == 'I' || id[j] == 'L' || id[j] == 'O' || id[j] == 'U' {
				t.Fatalf("NewID() = %q contains an invalid Crockford character", id)
			}
		}
	}
}

// TestNewIDMonotonic verifies lexical ordering matches creation order.
// TestNewIDMonotonic 验证字典序与创建顺序一致。
func TestNewIDMonotonic(t *testing.T) {
	previous := NewID()
	for i := 0; i < 512; i++ {
		current := NewID()
		if current <= previous {
			t.Fatalf("NewID() not monotonic: %q <= %q", current, previous)
		}
		if !ValidID(current) {
			t.Fatalf("NewID() = %q, want a valid ULID", current)
		}
		previous = current
	}
}

// TestNewIDConcurrent verifies uniqueness under concurrent generation.
// TestNewIDConcurrent 验证并发生成的唯一性。
func TestNewIDConcurrent(t *testing.T) {
	const (
		workers       = 8
		perWorker     = 64
		expectedTotal = workers * perWorker
	)

	seen := make(map[string]struct{}, expectedTotal)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				id := NewID()
				if !ValidID(id) {
					t.Errorf("NewID() = %q, want a valid ULID", id)
					return
				}
				mu.Lock()
				if _, duplicate := seen[id]; duplicate {
					t.Errorf("NewID() produced duplicate %q", id)
				}
				seen[id] = struct{}{}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(seen) != expectedTotal {
		t.Fatalf("unique IDs = %d, want %d", len(seen), expectedTotal)
	}
}

// TestValidID verifies canonical ULID validation.
// TestValidID 验证规范 ULID 校验。
func TestValidID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{name: "generated", id: "01ARZ3NDEKTSV4RRFFQ69G5FAV", want: true},
		{name: "all zeros", id: "00000000000000000000000000", want: true},
		{name: "empty", id: "", want: false},
		{name: "too short", id: strings.Repeat("A", 25), want: false},
		{name: "too long", id: strings.Repeat("A", 27), want: false},
		{name: "lowercase", id: "01arz3ndektsv4rrffq69g5fav", want: false},
		{name: "forbidden I", id: "01ARZ3NDEKTSV4RRFFQ69G5FAI", want: false},
		{name: "forbidden L", id: "01ARZ3NDEKTSV4RRFFQ69G5FAL", want: false},
		{name: "forbidden O", id: "01ARZ3NDEKTSV4RRFFQ69G5FAO", want: false},
		{name: "forbidden U", id: "01ARZ3NDEKTSV4RRFFQ69G5FAU", want: false},
		{name: "punctuation", id: "01ARZ3NDEKTSV4RRFFQ69G5FA!", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidID(tc.id); got != tc.want {
				t.Fatalf("ValidID(%q) = %v, want %v", tc.id, got, tc.want)
			}
		})
	}
}

// TestParseID verifies ULID parsing and error sentinel.
// TestParseID 验证 ULID 解析与错误哨兵。
func TestParseID(t *testing.T) {
	id := NewID()
	got, err := ParseID(id)
	if err != nil {
		t.Fatalf("ParseID() unexpected error: %v", err)
	}
	if got != id {
		t.Fatalf("ParseID() = %q, want %q", got, id)
	}

	invalid := []string{"", "not-a-ulid", "01arz3ndektsv4rrffq69g5fav"}
	for _, value := range invalid {
		parsed, err := ParseID(value)
		if !errors.Is(err, ErrInvalidID) {
			t.Fatalf("ParseID(%q) error = %v, want ErrInvalidID", value, err)
		}
		if parsed != "" {
			t.Fatalf("ParseID(%q) = %q, want empty string", value, parsed)
		}
	}
}

// TestIncrementRandomCarry verifies big-endian carry propagation.
// TestIncrementRandomCarry 验证大端进位传播。
func TestIncrementRandomCarry(t *testing.T) {
	var random [ulidRandomBytes]byte
	random[ulidRandomBytes-1] = 0xFF

	incrementRandom(&random)
	if random[ulidRandomBytes-1] != 0 {
		t.Fatalf("last byte = %d, want 0", random[ulidRandomBytes-1])
	}
	if random[ulidRandomBytes-2] != 1 {
		t.Fatalf("second-to-last byte = %d, want 1", random[ulidRandomBytes-2])
	}
	for i := 0; i < ulidRandomBytes-2; i++ {
		if random[i] != 0 {
			t.Fatalf("byte %d = %d, want 0", i, random[i])
		}
	}
}

// TestSeedRandomDeterministic verifies fallback seeding is deterministic.
// TestSeedRandomDeterministic 验证回退播种的确定性。
func TestSeedRandomDeterministic(t *testing.T) {
	var first, second, other [ulidRandomBytes]byte
	seedRandom(&first, 42)
	seedRandom(&second, 42)
	seedRandom(&other, 43)

	if first != second {
		t.Fatal("seedRandom() is not deterministic for the same seed")
	}
	if first == other {
		t.Fatal("seedRandom() produced identical output for different seeds")
	}
}
