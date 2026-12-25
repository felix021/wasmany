package nib

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
)

// ParsePlist reads a binary or XML property list as map[string]any, []any and
// scalars. XML numbers and dates stay strings.
func ParsePlist(data []byte) (any, error) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		v, err := parseBPlist(data)
		return plainPlist(v), err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if t, ok := tok.(xml.StartElement); ok && t.Name.Local != "plist" {
			return xmlPlist(dec, t, 0)
		}
	}
}

func plainPlist(v any) any {
	switch v := v.(type) {
	case plistDict:
		m := make(map[string]any, len(v.entries))
		for _, e := range v.entries {
			m[e.key] = plainPlist(e.val)
		}
		return m
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = plainPlist(v[i])
		}
		return out
	}
	return v
}

func xmlPlist(dec *xml.Decoder, start xml.StartElement, depth int) (any, error) {
	if depth > maxBPlistDepth {
		return nil, errors.New("property list is nested too deeply")
	}
	kind := start.Name.Local
	var dict map[string]any
	var list []any
	if kind == "dict" {
		dict = map[string]any{}
	} else if kind == "array" {
		list = []any{}
	}
	var text, key string
	hasKey := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			text += string(t)
		case xml.StartElement:
			if kind == "dict" && t.Name.Local == "key" {
				if err := dec.DecodeElement(&key, &t); err != nil {
					return nil, err
				}
				hasKey = true
				continue
			}
			v, err := xmlPlist(dec, t, depth+1)
			if err != nil {
				return nil, err
			}
			if kind == "dict" {
				if !hasKey {
					return nil, errors.New("property list dict value without key")
				}
				dict[key] = v
				hasKey = false
			} else if kind == "array" {
				list = append(list, v)
			}
		case xml.EndElement:
			switch kind {
			case "dict":
				return dict, nil
			case "array":
				return list, nil
			case "true", "false":
				return kind == "true", nil
			case "string":
				return text, nil
			}
			return strings.TrimSpace(text), nil
		}
	}
}
