// Tests der reinen Helfer: Erwähnungen, Dateinamen, Textregeln.
package lifecycle

import "testing"

func TestHasMentionWiePython(t *testing.T) {
	cases := map[string]bool{
		"hallo welt":             false,
		"@zap schau mal":         true,
		"a@b.de schreibt":        false,
		"a.b@c.de":               false,
		"@ZAP":                   true,
		"x @ada":                 true,
		"@":                      false,
		"@1nur":                  false,
		"@_x":                    false,
		"frage @mensch?":         true,
		"Grüße, kein Zeichen @ ": false,
		"Grüße @zap":             true,
	}
	for text, want := range cases {
		if got := HasMention(text); got != want {
			t.Errorf("HasMention(%q) = %v, will %v", text, got, want)
		}
	}
}

func TestSlugifyUndAnhangsname(t *testing.T) {
	cases := map[string]string{
		"Mein Foto.PNG": "mein-foto.png",
		"Bild Ü.jpg":    "bild-ue.jpg",
		"Größe 2.jpeg":  "groesse-2.jpeg",
		"---.gif":       "bild.gif",
		"ticket.webp":   "ticket.webp",
	}
	for source, want := range cases {
		got, err := attachmentName(source)
		if err != nil {
			t.Fatalf("attachmentName(%q) = %v", source, err)
		}
		if got != want {
			t.Errorf("attachmentName(%q) = %q, will %q", source, got, want)
		}
	}
	if _, err := attachmentName("notiz.txt"); err == nil {
		t.Fatal("Textdatei wurde angenommen")
	}
	// Umlaute und Akzente jenseits der Ersetzung entscheidet die Python-CLI.
	if _, err := attachmentName("Cafe\u0301.png"); err == nil {
		t.Fatal("Akzent wurde nicht weitergegeben")
	}
}

func TestTextregeln(t *testing.T) {
	if got := pySplit("  ein \t zwei\n drei "); got != "ein zwei drei" {
		t.Errorf("pySplit = %q", got)
	}
	if got := truncateRunes("äöüß", 2); got != "äö" {
		t.Errorf("truncateRunes = %q", got)
	}
	if got := numberOf("T-12"); got != 12 {
		t.Errorf("numberOf = %d", got)
	}
	if got := numberOf("quatsch"); got != 0 {
		t.Errorf("numberOf = %d", got)
	}
	stem, suffix := pySplitext("bild-2.png")
	if stem != "bild-2" || suffix != ".png" {
		t.Errorf("pySplitext = %q, %q", stem, suffix)
	}
}

func TestMaxCostWiePython(t *testing.T) {
	cases := map[string]any{
		"":       nil,
		"1,5":    1.5,
		"1_0":    10.0,
		"1e-400": 0.0,
		"-0.5":   "Kostenlimit muss eine Zahl ab 0 sein: '-0.5'",
		"-1":     "Kostenlimit muss eine Zahl ab 0 sein: '-1'",
		"inf":    "Kostenlimit muss eine Zahl ab 0 sein: 'inf'",
		"1e400":  "Kostenlimit muss eine Zahl ab 0 sein: '1e400'",
		"nan":    "Kostenlimit muss eine Zahl ab 0 sein: 'nan'",
		"abc":    "Ungültiges Kostenlimit: 'abc'",
		"0x1p3":  "Ungültiges Kostenlimit: '0x1p3'",
		"-0x1p3": "Ungültiges Kostenlimit: '-0x1p3'",
		"1.2.3":  "Ungültiges Kostenlimit: '1.2.3'",
	}
	for raw, want := range cases {
		got, err := maxCost(raw)
		switch expected := want.(type) {
		case nil:
			if err != nil || got != nil {
				t.Errorf("maxCost(%q) = %v, %v, will nil", raw, got, err)
			}
		case float64:
			value, ok := got.(float64)
			if err != nil || !ok || value != expected {
				t.Errorf("maxCost(%q) = %v, %v, will %v", raw, got, err, expected)
			}
		case string:
			if err == nil || err.Error() != expected {
				t.Errorf("maxCost(%q) = %v, will %q", raw, err, expected)
			}
		}
	}
}
