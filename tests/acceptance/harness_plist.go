// Kleiner XML-plist-Leser und -Schreiber für die Wächter-Tests. Er deckt nur
// die Typen ab, die launchd hier sieht: dict, array, string, integer, real,
// true, false. Damit bleibt die Suite ohne zusätzliche Abhängigkeit.
package acceptance

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ReadPlist liest eine XML-plist in native Go-Werte.
func ReadPlist(c *Case, path string) map[string]any {
	c.T.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		c.T.Fatalf("plist %s: %v", path, err)
	}
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	value, err := parsePlistValue(decoder)
	if err != nil {
		c.T.Fatalf("plist %s: %v", path, err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		c.T.Fatalf("plist %s: Wurzel ist kein dict", path)
	}
	return object
}

// WritePlist schreibt ein dict als XML-plist.
func WritePlist(c *Case, path string, value map[string]any) {
	c.T.Helper()
	var out strings.Builder
	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	out.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" " +
		"\"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	out.WriteString("<plist version=\"1.0\">\n")
	writePlistValue(&out, value)
	out.WriteString("</plist>\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		c.T.Fatalf("plist %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(out.String()), 0o666); err != nil {
		c.T.Fatalf("plist %s: %v", path, err)
	}
}

func writePlistValue(out *strings.Builder, value any) {
	switch typed := value.(type) {
	case map[string]any:
		out.WriteString("<dict>\n")
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		for _, key := range keys {
			out.WriteString("<key>")
			_ = xml.EscapeText(out, []byte(key))
			out.WriteString("</key>\n")
			writePlistValue(out, typed[key])
		}
		out.WriteString("</dict>\n")
	case []any:
		out.WriteString("<array>\n")
		for _, item := range typed {
			writePlistValue(out, item)
		}
		out.WriteString("</array>\n")
	case []string:
		out.WriteString("<array>\n")
		for _, item := range typed {
			writePlistValue(out, item)
		}
		out.WriteString("</array>\n")
	case string:
		out.WriteString("<string>")
		_ = xml.EscapeText(out, []byte(typed))
		out.WriteString("</string>\n")
	case bool:
		if typed {
			out.WriteString("<true/>\n")
		} else {
			out.WriteString("<false/>\n")
		}
	case int:
		fmt.Fprintf(out, "<integer>%d</integer>\n", typed)
	case int64:
		fmt.Fprintf(out, "<integer>%d</integer>\n", typed)
	case float64:
		fmt.Fprintf(out, "<real>%s</real>\n", strconv.FormatFloat(typed, 'g', -1, 64))
	case nil:
		out.WriteString("<string></string>\n")
	default:
		fmt.Fprintf(out, "<string>%v</string>\n", typed)
	}
}

func parsePlistValue(decoder *xml.Decoder) (any, error) {
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "plist":
			// Inhalt weiterlesen.
		case "dict":
			return parsePlistDict(decoder)
		case "array":
			return parsePlistArray(decoder)
		case "string":
			var text string
			if err := decoder.DecodeElement(&text, &start); err != nil {
				return nil, err
			}
			return text, nil
		case "integer":
			var text string
			if err := decoder.DecodeElement(&text, &start); err != nil {
				return nil, err
			}
			parsed, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
			if err != nil {
				return nil, err
			}
			return parsed, nil
		case "real":
			var text string
			if err := decoder.DecodeElement(&text, &start); err != nil {
				return nil, err
			}
			parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
			if err != nil {
				return nil, err
			}
			return parsed, nil
		case "true":
			if err := decoder.Skip(); err != nil {
				return nil, err
			}
			return true, nil
		case "false":
			if err := decoder.Skip(); err != nil {
				return nil, err
			}
			return false, nil
		}
	}
}

func parsePlistDict(decoder *xml.Decoder) (map[string]any, error) {
	out := map[string]any{}
	var key string
	haveKey := false
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch typed := token.(type) {
		case xml.StartElement:
			if typed.Name.Local == "key" {
				var text string
				if err := decoder.DecodeElement(&text, &typed); err != nil {
					return nil, err
				}
				key = text
				haveKey = true
				continue
			}
			value, err := parsePlistElement(decoder, typed)
			if err != nil {
				return nil, err
			}
			if haveKey {
				out[key] = value
				haveKey = false
			}
		case xml.EndElement:
			if typed.Name.Local == "dict" {
				return out, nil
			}
		}
	}
}

func parsePlistArray(decoder *xml.Decoder) ([]any, error) {
	out := []any{}
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		switch typed := token.(type) {
		case xml.StartElement:
			value, err := parsePlistElement(decoder, typed)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		case xml.EndElement:
			if typed.Name.Local == "array" {
				return out, nil
			}
		}
	}
}

func parsePlistElement(decoder *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		return parsePlistDict(decoder)
	case "array":
		return parsePlistArray(decoder)
	case "string":
		var text string
		if err := decoder.DecodeElement(&text, &start); err != nil {
			return nil, err
		}
		return text, nil
	case "integer":
		var text string
		if err := decoder.DecodeElement(&text, &start); err != nil {
			return nil, err
		}
		return strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	case "real":
		var text string
		if err := decoder.DecodeElement(&text, &start); err != nil {
			return nil, err
		}
		return strconv.ParseFloat(strings.TrimSpace(text), 64)
	case "true":
		return true, decoder.Skip()
	case "false":
		return false, decoder.Skip()
	}
	return nil, decoder.Skip()
}
