// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"regexp"
	"strings"
)

// RedactSecrets masks credential values in a config preview.
//
// `xylem setup --dry-run` prints the whole target file, and that output gets
// pasted into issues and chats. A token that is already in settings.json was
// written by an earlier run, so the preview must not reproduce it. Only
// previews go through here; the real write path stays byte-for-byte unchanged.
//
// The rule is deliberately conservative: a key has to *look* like a credential
// before its value is touched, and a value shorter than minSecretLength is
// left alone so configuration switches (`key: "on"`) survive intact.

// minSecretLength is the shortest value treated as a credential. A real token
// is far longer; "on"/"true"/"yes" are not.
const minSecretLength = 6

var (
	// The bare-value branch must not swallow a nested object or another quoted
	// key: `{"env":{"TOKEN":"..."}}` has to match each pair separately, or the
	// inner credential would be consumed by the outer non-credential key.
	jsonFieldGlobalRe = regexp.MustCompile(`"([^"\\]+)"(\s*:\s*)("(?:[^"\\]|\\.)*"|[^,\s{}\[\]":]+)`)
	exportVarRe       = regexp.MustCompile(`^(\s*(?:export|set)\s+)([A-Za-z_][A-Za-z0-9_]*)(=)(.*)$`)
	kvFieldRe         = regexp.MustCompile(`^(\s*)([A-Za-z0-9_.\-\[\]"']+)(\s*(?:=|:)\s*)(.*)$`)
)

// RedactSecrets returns content with every credential-looking value replaced
// by ***, plus the number of values it masked. An already-redacted text is
// returned unchanged (the replacement is shorter than minSecretLength).
func RedactSecrets(content string) (string, int) {
	lines := strings.Split(content, "\n")
	count := 0
	for i, line := range lines {
		out, n := redactLine(line)
		if n > 0 {
			lines[i] = out
			count += n
		}
	}
	return strings.Join(lines, "\n"), count
}

// redactLine masks credential values on one line. A config line usually
// carries one, but a compact JSON document puts many on the same line, so the
// JSON shape is applied repeatedly and each match is rebuilt in place.
func redactLine(line string) (string, int) {
	if out, n := redactJSONFields(line); n > 0 {
		return out, n
	}
	if m := exportVarRe.FindStringSubmatch(line); m != nil {
		if !isCredentialKey(m[2]) {
			return line, 0
		}
		value, ok := redactValue(m[2], m[4])
		if !ok {
			return line, 0
		}
		return m[1] + m[2] + m[3] + value, 1
	}
	if m := kvFieldRe.FindStringSubmatch(line); m != nil {
		key := strings.Trim(m[2], `"'`)
		if !isCredentialKey(key) {
			return line, 0
		}
		value, ok := redactValue(key, m[4])
		if !ok {
			return line, 0
		}
		return m[1] + m[2] + m[3] + value, 1
	}
	return line, 0
}

// redactJSONFields rewrites every credential-looking "key": value pair on a
// line, leaving the rest of the bytes (separators, other fields) in place.
func redactJSONFields(line string) (string, int) {
	matches := jsonFieldGlobalRe.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return line, 0
	}
	var b strings.Builder
	last, count := 0, 0
	for _, m := range matches {
		key := line[m[2]:m[3]]
		if !isCredentialKey(key) {
			continue
		}
		valueStart, valueEnd := m[6], m[7]
		if valueStart < 0 {
			continue
		}
		masked, ok := redactValue(key, line[valueStart:valueEnd])
		if !ok {
			continue
		}
		b.WriteString(line[last:valueStart])
		b.WriteString(masked)
		last = valueEnd
		count++
	}
	if count == 0 {
		return line, 0
	}
	b.WriteString(line[last:])
	return b.String(), count
}

// redactValue replaces the value part of a key/value pair. Both quoted and
// bare values are supported; a trailing comment or comma after a quoted value
// is preserved.
func redactValue(key, val string) (string, bool) {
	if val == "" {
		return val, false
	}
	switch val[0] {
	case '"', '\'':
		quote := val[0]
		end := closingQuote(val, quote)
		if end < 0 {
			return val, false
		}
		masked, ok := maskValue(key, val[1:end])
		if !ok {
			return val, false
		}
		return string(quote) + masked + string(quote) + val[end+1:], true
	}
	// Bare value: a comment starts at whitespace followed by '#'.
	body, suffix := val, ""
	if i := bareValueEnd(val); i >= 0 {
		body, suffix = val[:i], val[i:]
	}
	masked, ok := maskValue(key, strings.TrimSpace(body))
	if !ok {
		return val, false
	}
	// Keep the original trailing spacing that separated the value from the
	// comment (if any) intact.
	return masked + suffix, true
}

// closingQuote returns the index of the quote that closes val[0], honouring
// backslash escapes for double quotes. It returns -1 when the value is not
// terminated on this line.
func closingQuote(val string, quote byte) int {
	for i := 1; i < len(val); i++ {
		if quote == '"' && val[i] == '\\' {
			i++
			continue
		}
		if val[i] == quote {
			return i
		}
	}
	return -1
}

// bareValueEnd finds a " #" comment start inside a bare value.
func bareValueEnd(val string) int {
	for i := 1; i < len(val); i++ {
		if val[i] == '#' && (val[i-1] == ' ' || val[i-1] == '\t') {
			return i - 1
		}
	}
	return -1
}

// maskValue is the length gate plus the Authorization special case: an
// `Authorization: Bearer <token>` line keeps its scheme word and hides only
// the credential, because the scheme is the part a reader needs.
func maskValue(key, inner string) (string, bool) {
	if len(inner) < minSecretLength {
		return inner, false
	}
	if compactKey(strings.ToLower(strings.TrimSpace(key))) == "authorization" {
		if scheme, rest, ok := strings.Cut(inner, " "); ok && isAuthScheme(scheme) && strings.TrimSpace(rest) != "" {
			masked := scheme + " ***"
			if masked == inner {
				return inner, false
			}
			return masked, true
		}
	}
	if inner == "***" {
		return inner, false
	}
	return "***", true
}

func isAuthScheme(s string) bool {
	switch strings.ToLower(s) {
	case "bearer", "basic", "token", "digest", "apikey":
		return true
	}
	return false
}

// isCredentialKey reports whether a key name denotes a secret. Matching is
// case-insensitive and ignores -/_ so api_key, api-key and apikey agree. A
// word that merely ends in "key" without a separator (monkey) does not match:
// the suffix rule needs a segment boundary, and the exact list covers the
// concatenated spellings.
func isCredentialKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(strings.Trim(key, `"'`)))
	if lower == "" {
		return false
	}
	switch compactKey(lower) {
	case "authorization", "xapikey", "apikey", "authtoken", "accesstoken",
		"refreshtoken", "clientsecret", "password", "passwd", "secret", "token", "key":
		return true
	}
	last := lower
	if i := lastIndexAny(lower, "-_"); i >= 0 {
		last = lower[i+1:]
	}
	switch last {
	case "key", "token", "secret", "password", "passwd":
		return true
	}
	return false
}

// compactKey drops the separators that carry no meaning in a credential key
// name, so x-api-key, X_API_KEY and xapikey compare equal.
func compactKey(key string) string {
	key = strings.ReplaceAll(key, "-", "")
	key = strings.ReplaceAll(key, "_", "")
	return key
}

func lastIndexAny(s, chars string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if strings.IndexByte(chars, s[i]) >= 0 {
			return i
		}
	}
	return -1
}
