// Kommentarnummern beim Schreiben: ungültige, boolesche und doppelte Werte
// werden wie in `store._write_comments` fortlaufend ersetzt.
package store

import (
	"testing"

	"github.com/thilob97/heddle/internal/pyjson"
)

func TestKommentarNummernRandfaelle(t *testing.T) {
	db := openLockTestDB(t)
	ticket := pyjson.New().
		Set("id", "T-1").
		Set("title", "Nummern").
		Set("status", "todo").
		Set("comments", pyjson.Array{
			pyjson.New().Set("n", int64(-2)).Set("text", "ungueltig"),
			pyjson.New().Set("n", true).Set("text", "bool"),
			pyjson.New().Set("n", int64(1)).Set("text", "eins"),
			pyjson.New().Set("n", int64(1)).Set("text", "doppelt"),
		})
	err := db.Locked(func(tx *Tx) error {
		return WriteTicket(tx, "T-1", ticket)
	})
	if err != nil {
		t.Fatalf("Ticket schreiben: %v", err)
	}
	row, err := db.TicketData("T-1")
	if err != nil {
		t.Fatalf("Ticket lesen: %v", err)
	}
	numbers := []int64{}
	texts := []string{}
	for _, comment := range row.Comments {
		numbers = append(numbers, comment.N)
		texts = append(texts, comment.Text.String)
	}
	wantNumbers := []int64{1, 2, 3, 4}
	if len(numbers) != len(wantNumbers) {
		t.Fatalf("Nummern %v", numbers)
	}
	for index, want := range wantNumbers {
		if numbers[index] != want {
			t.Fatalf("Nummern %v, erwartet %v", numbers, wantNumbers)
		}
	}
	wantTexts := []string{"ungueltig", "bool", "eins", "doppelt"}
	for index, want := range wantTexts {
		if texts[index] != want {
			t.Fatalf("Texte %v, erwartet %v", texts, wantTexts)
		}
	}
}
