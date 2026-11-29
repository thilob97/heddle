package clock

import (
	"strings"
	"testing"
	"time"
)

func TestParseMillisekundenUndISO(t *testing.T) {
	if value, err := Parse("1800000000000"); err != nil || value != 1800000000000 {
		t.Fatalf("Millisekunden = %d, %v", value, err)
	}
	if value, err := Parse("+5"); err != nil || value != 5 {
		t.Fatalf("Plus = %d, %v", value, err)
	}
	// ISO ohne Zone gilt lokal; mit Z in UTC.
	local := time.Date(2026, 11, 28, 12, 0, 0, 267_000_000, time.Local)
	if value, err := Parse("2026-11-28T12:00:00.267"); err != nil || value != local.UnixMilli() {
		t.Fatalf("lokal = %d, %v, will %d", value, err, local.UnixMilli())
	}
	utc := time.Date(2026, 11, 28, 12, 0, 0, 267_000_000, time.UTC)
	if value, err := Parse("2026-11-28T12:00:00.267Z"); err != nil || value != utc.UnixMilli() {
		t.Fatalf("Z = %d, %v, will %d", value, err, utc.UnixMilli())
	}
	offset := time.Date(2026, 11, 28, 12, 0, 0, 0, time.FixedZone("", 2*3600))
	if value, err := Parse("2026-11-28T12:00:00+02:00"); err != nil || value != offset.UnixMilli() {
		t.Fatalf("Offset = %d, %v, will %d", value, err, offset.UnixMilli())
	}
}

func TestParseFehlerWieFab(t *testing.T) {
	_, err := Parse("gestern")
	if err == nil || !strings.Contains(err.Error(), "HEDDLE_NOW ist keine ISO-Zeit und keine Millisekunden: 'gestern'") {
		t.Fatalf("Fehler = %v", err)
	}
}

func TestISOUTCMillisOhneZone(t *testing.T) {
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).UnixMilli()
	if value, ok := ISOUTCMillis("2026-01-02T03:04:05"); !ok || value != want {
		t.Fatalf("ISOUTCMillis = %d, %v, will %d", value, ok, want)
	}
	if _, ok := ISOUTCMillis("keine Zeit"); ok {
		t.Fatal("kaputte Zeit wurde gelesen")
	}
}
