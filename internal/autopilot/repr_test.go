// Die Fehlerzeile der Autopilot-Schleife muss Pythons `repr(exc)` gleichen.
package autopilot

import (
	"errors"
	"testing"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/store"
)

func TestPythonReprWiePython(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			"FabError mit Apostroph",
			store.UserError{Msg: "O'Reilly sagt nein"},
			`FabError("O'Reilly sagt nein")`,
		},
		{
			"FabError mit Anfuehrungszeichen",
			store.UserError{Msg: `er sagte "nein"`},
			`FabError('er sagte "nein"')`,
		},
		{
			"FabError mit Zeilenumbruch",
			store.UserError{Msg: "erste\nzweite"},
			`FabError('erste\nzweite')`,
		},
		{
			"HcError",
			&hc.Error{Msg: "hc ls --json: kaputt"},
			`HcError('hc ls --json: kaputt')`,
		},
		{
			"HerdrError",
			&hc.HerdrError{Msg: "kein Fenster"},
			`HerdrError('kein Fenster')`,
		},
		{
			"unbekannter Fehler wird FabError",
			errors.New("kaputt"),
			`FabError('kaputt')`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := pythonRepr(test.err); got != test.want {
				t.Fatalf("pythonRepr = %s, will %s", got, test.want)
			}
		})
	}
}
