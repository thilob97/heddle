package cli

import (
	"errors"
	"testing"
)

func TestSplitAddLiestMehrerePfade(t *testing.T) {
	extra, rest, err := splitAdd([]string{"--json", "--add", "a", "b", "c"})
	if err != nil || len(extra) != 3 || extra[2] != "c" {
		t.Fatalf("splitAdd = %v, %v", extra, err)
	}
	if len(rest) != 1 || rest[0] != "--json" {
		t.Fatalf("Rest = %v", rest)
	}
	extra, rest, err = splitAdd([]string{"--add=x", "--json"})
	if err != nil || len(extra) != 1 || extra[0] != "x" || len(rest) != 1 {
		t.Fatalf("--add=x = %v %v %v", extra, rest, err)
	}
	if _, _, err := splitAdd([]string{"--add", "--json"}); !errors.Is(err, errUsage) {
		t.Errorf("leeres --add = %v, will Weitergabe", err)
	}
}

func TestDurationWieCliduration(t *testing.T) {
	if got := durationText(0); got != "0 min" {
		t.Errorf("0 ms: %q", got)
	}
	if got := durationText(3*3_600_000 + 30*60_000); got != "3 h 30 min" {
		t.Errorf("3,5 h: %q", got)
	}
	if got := durationText(50 * 3_600_000); got != "2 d 2 h" {
		t.Errorf("50 h: %q", got)
	}
}

func TestRoundEven(t *testing.T) {
	if got := roundEven(2.5); got != 2 {
		t.Errorf("roundEven(2.5) = %d", got)
	}
	if got := roundEven(3.5); got != 4 {
		t.Errorf("roundEven(3.5) = %d", got)
	}
}
