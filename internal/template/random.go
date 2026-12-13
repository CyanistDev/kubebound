package template

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"kubebound/internal/placeholder"
)

// StoredValue is a random value saved for an App (the caller encrypts it).
// Keys are "var:<name>" for random fields and "inline:<call key>" for
// random.*() calls written directly in the YAML.
type StoredValue struct {
	Value     string `json:"value"`
	SpecKey   string `json:"specKey"` // settings used to create it; a change is reported, the value is kept
	Sensitive bool   `json:"sensitive"`
}

// NameTaken reports whether name is already used in the target cluster.
// unique is RandomSettings.Unique ("namespace" or a Kind).
type NameTaken func(ctx context.Context, unique, name string) (bool, error)

const (
	defaultCharset   = "lower-alnum"
	maxRandomLength  = 256
	maxUniqueRetries = 10
)

const (
	lowerLetters = "abcdefghijklmnopqrstuvwxyz"
	upperLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits       = "0123456789"
)

// BuiltinCharsets can be used by name everywhere. Admin-defined charsets are
// added on top and cannot replace these.
var BuiltinCharsets = map[string]string{
	"lower-alnum": lowerLetters + digits, // first character is always a letter (Kubernetes names)
	"alnum":       lowerLetters + upperLetters + digits,
	"hex":         "0123456789abcdef",
	"digits":      digits,
	"base64url":   lowerLetters + upperLetters + digits + "-_",
	// Symbols chosen to be safe inside quoted YAML and shell strings.
	"password": lowerLetters + upperLetters + digits + "-_.~+=@%",
}

// BuiltinCharsetOrder is the order the built-in charsets are shown in.
var BuiltinCharsetOrder = []string{"lower-alnum", "alnum", "hex", "digits", "password", "base64url"}

// inlineCharsets maps random.<kind>(n) to a charset.
var inlineCharsets = map[string]string{
	"hex":       "hex",
	"string":    "alnum",
	"lower":     "lower-alnum",
	"digits":    "digits",
	"password":  "password",
	"base64url": "base64url",
}

// specKey describes settings in text so a later render can see if they changed.
func specKey(s RandomSettings) string {
	return fmt.Sprintf("charset=%s chars=%q len=%d prefix=%q suffix=%q unique=%s",
		s.Charset, s.Chars, s.Length, s.Prefix, s.Suffix, s.Unique)
}

// settingsForCall turns an inline random.*() call into settings.
func settingsForCall(call placeholder.RandomCall) (RandomSettings, error) {
	if call.Kind == "charset" {
		return RandomSettings{Charset: call.Set, Length: call.Length}, nil
	}
	charset, ok := inlineCharsets[call.Kind]
	if !ok {
		return RandomSettings{}, fmt.Errorf("unknown random.%s", call.Kind)
	}
	return RandomSettings{Charset: charset, Length: call.Length}, nil
}

// checkSettings validates settings before use or save.
func checkSettings(s RandomSettings, custom map[string]string) error {
	if s.Length < 1 || s.Length > maxRandomLength {
		return fmt.Errorf("length must be 1-%d", maxRandomLength)
	}
	if s.Chars != "" {
		return checkChars(s.Chars)
	}
	_, err := charsetFor(s, custom)
	return err
}

func charsetFor(s RandomSettings, custom map[string]string) (string, error) {
	if s.Chars != "" {
		return s.Chars, nil
	}
	name := s.Charset
	if name == "" {
		name = defaultCharset
	}
	if chars, ok := BuiltinCharsets[name]; ok {
		return chars, nil
	}
	if chars, ok := custom[name]; ok {
		return chars, nil
	}
	return "", fmt.Errorf("unknown charset %q", name)
}

// checkChars rejects characters that could break YAML or shell quoting.
func checkChars(chars string) error {
	if len(chars) < 2 {
		return errors.New("charset needs at least 2 characters")
	}
	for _, r := range chars {
		if r <= ' ' || r > '~' || strings.ContainsRune(`"'\$`+"`", r) {
			return fmt.Errorf("character %q not allowed (printable ASCII without spaces, quotes, \\ or $)", r)
		}
	}
	return nil
}

// ValidateCharsets checks admin-defined charsets before they are saved.
func ValidateCharsets(custom map[string]string) error {
	for name, chars := range custom {
		if _, builtin := BuiltinCharsets[name]; builtin {
			return fmt.Errorf("charset %q is built in and cannot be redefined", name)
		}
		if err := checkChars(chars); err != nil {
			return fmt.Errorf("charset %q: %w", name, err)
		}
	}
	return nil
}

// Generate creates one new value: prefix + random characters + suffix.
func Generate(s RandomSettings, custom map[string]string) (string, error) {
	if err := checkSettings(s, custom); err != nil {
		return "", err
	}
	chars, _ := charsetFor(s, custom)
	// Names must start with a letter; only needed when there is no prefix.
	letterFirst := s.Chars == "" && (s.Charset == "" || s.Charset == defaultCharset) && s.Prefix == ""

	var body strings.Builder
	for i := 0; i < s.Length; i++ {
		set := chars
		if i == 0 && letterFirst {
			set = lowerLetters
		}
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return "", fmt.Errorf("read random bytes: %w", err)
		}
		body.WriteByte(set[index.Int64()])
	}
	return s.Prefix + body.String() + s.Suffix, nil
}

// NewUUID returns a random (version 4) UUID.
func NewUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// randomStore hands out random values during one render: stored ones first,
// new ones otherwise. It records everything used, which the caller saves.
type randomStore struct {
	ctx     context.Context
	stored  map[string]StoredValue
	custom  map[string]string
	taken   NameTaken
	used    map[string]StoredValue
	changed []string
}

func newRandomStore(ctx context.Context, stored map[string]StoredValue, custom map[string]string, taken NameTaken) *randomStore {
	return &randomStore{ctx: ctx, stored: stored, custom: custom, taken: taken, used: map[string]StoredValue{}}
}

// get returns the value for key, creating it from settings if the app has none yet.
func (r *randomStore) get(key string, s RandomSettings, sensitive bool) (string, error) {
	if v, ok := r.used[key]; ok {
		return v.Value, nil
	}
	if v, ok := r.stored[key]; ok {
		if v.SpecKey != specKey(s) {
			r.changed = append(r.changed, key)
		}
		v.Sensitive = v.Sensitive || sensitive
		r.used[key] = v
		return v.Value, nil
	}

	value, err := r.generateUnique(s)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	r.used[key] = StoredValue{Value: value, SpecKey: specKey(s), Sensitive: sensitive}
	return value, nil
}

// getUUID is get for random.uuid().
func (r *randomStore) getUUID(key string) (string, error) {
	if v, ok := r.used[key]; ok {
		return v.Value, nil
	}
	if v, ok := r.stored[key]; ok {
		r.used[key] = v
		return v.Value, nil
	}
	value, err := NewUUID()
	if err != nil {
		return "", err
	}
	r.used[key] = StoredValue{Value: value, SpecKey: "uuid"}
	return value, nil
}

// inline answers random.*() calls for the placeholder renderer.
func (r *randomStore) inline(call placeholder.RandomCall) (string, error) {
	key := "inline:" + call.Key
	if call.Kind == "uuid" {
		return r.getUUID(key)
	}
	s, err := settingsForCall(call)
	if err != nil {
		return "", err
	}
	return r.get(key, s, false)
}

func (r *randomStore) generateUnique(s RandomSettings) (string, error) {
	for attempt := 0; attempt < maxUniqueRetries; attempt++ {
		value, err := Generate(s, r.custom)
		if err != nil {
			return "", err
		}
		if s.Unique == "" {
			return value, nil
		}
		if r.taken == nil {
			return "", fmt.Errorf("unique=%s needs a cluster name check", s.Unique)
		}
		used, err := r.taken(r.ctx, s.Unique, value)
		if err != nil {
			return "", fmt.Errorf("check name %q: %w", value, err)
		}
		if !used {
			return value, nil
		}
	}
	return "", fmt.Errorf("no free %s name after %d tries; increase the length", s.Unique, maxUniqueRetries)
}
