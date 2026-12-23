package assistant

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// ribPattern runs first: a French account in RIB grouping, bank and
	// branch codes of 5 digits, an account number of 11 letters or digits and
	// a key of 2 digits, maybe after the FR and check digits of its IBAN.
	// ibanPattern's groups of four miss it, and the phone patterns could take
	// a piece of it.
	ribPattern = regexp.MustCompile(`(?i)\b(?:FR\d{2}` + numberSep + `?)?\d{5}` + numberSep + `?\d{5}` +
		numberSep + `?[A-Z0-9]{11}` + numberSep + `?\d{2}\b`)
	// ibanPattern runs next: an IBAN holds runs of digits a phone number
	// could match. Any case: people type them in lower case too. Groups are
	// joined by nothing or one numberSep, as banks print them or tables paste
	// them. It also matches a dive level and the words after it (« PA40 Port
	// Cros samedi »): maskIBANs keeps a match only when isIBAN says so.
	ibanPattern = regexp.MustCompile(`(?i)\b[A-Z]{2}\d{2}(?:` + numberSep + `?[A-Z0-9]{4}){2,7}(?:` + numberSep + `?[A-Z0-9]{1,3})?\b`)
	// emailPattern takes the whole local part RFC 5322 allows (o'connor@,
	// jean+club@), and letters, marks and digits of any script there and in
	// the domain (léa@, @école.fr), as the members import keeps them: a
	// partial capture would name another address.
	emailPattern = regexp.MustCompile("[\\pL\\pM\\pN.!#$%&'*+/=?^_`{|}~-]+@[\\pL\\pM\\pN-]+(?:\\.[\\pL\\pM\\pN-]+)+")
	// phonePattern has three alternatives, their groups joined by a
	// numberSep.
	//  1. a French number written in pairs after its leading 0;
	//  2. a French number with its country code, +33 or 0033, maybe in
	//     parentheses, maybe followed by the trunk zero in parentheses;
	//  3. any other number with + or 00 and a country code of 1 to 3 digits:
	//     8 to 15 digits in all, a closing parenthesis allowed after the code.
	phonePattern = regexp.MustCompile(`\b0[1-9](?:` + numberSep + `?\d{2}){4}\b` +
		`|\(?(?:\+|\b00)33\)?` + numberSep + `?(?:\(0\)` + numberSep + `?)?[1-9](?:` + numberSep + `?\d{2}){4}\b` +
		`|\(?(?:\+|\b00)[1-9](?:` + numberSep + `?\)?` + numberSep + `?\d){7,14}\b`)
)

// numberSep is what may sit between the groups of a phone number, an IBAN
// or a RIB: a dot, a dash, or a run of blanks (spaces of any kind, no-break
// ones included, and tabs, from a pasted table). Never a line break.
const numberSep = `(?:[\t\p{Zs}]+|[.-])`

// An IBAN is 15 characters at least (Norway's) and its account number is
// mostly digits: 12 at least with the check digits, in Europe. A dive level
// followed by words holds 2 to 6 digits.
const (
	ibanLength = 15
	ibanDigits = 10
)

// Mask hides what a trace or a suggestion must not hold: each address of
// text becomes [email 1], [email 2]… in order of appearance; phone numbers,
// IBANs and RIBs are replaced outright.
func Mask(text string) string {
	text, _ = mask(text, nil)
	return text
}

// mask is Mask with the addresses already numbered.
func mask(text string, emails []string) (string, []string) {
	text = maskIBANs(ribPattern.ReplaceAllString(text, "[iban]"))
	text = emailPattern.ReplaceAllStringFunc(text, func(m string) string {
		addr := strings.ToLower(m) // as secure.NormalizeEmail stores it: m holds no space
		i := slices.Index(emails, addr)
		if i < 0 {
			emails = append(emails, addr)
			i = len(emails) - 1
		}
		return "[email " + strconv.Itoa(i+1) + "]"
	})
	return phonePattern.ReplaceAllString(text, "[téléphone]"), emails
}

// MaskNumbers hides phone numbers, IBANs and RIBs and leaves addresses as
// written, for a reader who may see them. A number glued to an address, or
// one that is its local part, is masked all the same: the address breaks
// rather than the number getting through.
func MaskNumbers(text string) string {
	return phonePattern.ReplaceAllString(maskIBANs(ribPattern.ReplaceAllString(text, "[iban]")), "[téléphone]")
}

// maskIBANs replaces the IBANs of text. A match that is none (a dive level
// and the words after it) may run into the head of one, or stop inside one
// when its groups run out: the search starts again after its first
// character, not after its end.
func maskIBANs(text string) string {
	var b strings.Builder
	for {
		loc := ibanPattern.FindStringIndex(text)
		if loc == nil {
			break
		}
		_, size := utf8.DecodeRuneInString(text[loc[0]:])
		if isIBAN(text[loc[0]:loc[1]]) && !runsInto(text, loc[0]+size, loc[1]) {
			b.WriteString(text[:loc[0]] + "[iban]")
			text = text[loc[1]:]
			continue
		}
		b.WriteString(text[:loc[0]+size])
		text = text[loc[0]+size:]
	}
	b.WriteString(text)
	return b.String()
}

// runsInto reports an IBAN that starts in text[from:end], the rest of a
// match, and ends past it: the match is a dive level and words whose groups
// ran out inside that IBAN, and masking it would let the IBAN's tail through.
func runsInto(text string, from, end int) bool {
	loc := ibanPattern.FindStringIndex(text[from:])
	return loc != nil && from+loc[0] < end && from+loc[1] > end && isIBAN(text[from+loc[0]:from+loc[1]])
}

// isIBAN tells an IBAN match from a dive level and the words after it.
// Separators count for nothing.
func isIBAN(m string) bool {
	chars, digits := 0, 0
	for _, r := range m {
		if r == '\t' || unicode.Is(unicode.Zs, r) || r == '-' || r == '.' {
			continue
		}
		chars++
		if '0' <= r && r <= '9' {
			digits++
		}
	}
	return chars >= ibanLength && digits >= ibanDigits
}

// errMaskJSON reports a document MaskJSON cannot read. It quotes nothing of
// it: the document holds personal data.
var errMaskJSON = errors.New("mask JSON: malformed document")

// The keys whose string values are system ids the tools return and take
// back: no person writes them, and an outing id's dashes could pass for IBAN
// groups. A person's ref may be their address, which has to come back whole
// to be looked up, a phone number as its local part included: a trace masks it.
var (
	idKeys    = []string{`"id"`, `"ref"`}
	traceKeys = []string{`"id"`}
)

// MaskJSON applies Mask to every key and string value of a JSON document, its
// addresses numbered across the document, but the ids that hold no address: a
// model writes the arguments of its calls and may put an address anywhere. The
// document comes back otherwise as written: numbers and order are untouched. It masks what the strings
// say, not how they are encoded: in JSON a newline is a backslash and an n,
// an angle bracket a backslash and u003c, and either sticks to the number or
// the address after it, which Mask would then miss or misread.
func MaskJSON(doc []byte) ([]byte, error) {
	var emails []string
	return maskJSON(doc, traceKeys, true, func(value string) string {
		value, emails = mask(value, emails)
		return value
	})
}

// MaskJSONNumbers is MaskJSON with MaskNumbers: addresses and refs stay.
func MaskJSONNumbers(doc []byte) ([]byte, error) { return maskJSON(doc, idKeys, false, MaskNumbers) }

// maskJSON rewrites every string value of doc but those of ids with mask. In a
// trace it rewrites the keys too, and an id that holds an address.
func maskJSON(doc []byte, ids []string, trace bool, mask func(string) string) ([]byte, error) {
	out := make([]byte, 0, len(doc))
	keep := false // the next string is the value of an id key
	for i := 0; i < len(doc); {
		if doc[i] != '"' {
			out = append(out, doc[i])
			i++
			continue
		}
		end := i + 1 // scan to the closing quote
		for end < len(doc) && doc[end] != '"' {
			if doc[end] == '\\' {
				end++ // the escaped character is never the closing quote
			}
			end++
		}
		if end >= len(doc) {
			return nil, errMaskJSON
		}
		literal := doc[i : end+1]
		i = end + 1
		if next := bytes.TrimLeft(doc[i:], " \t\r\n"); len(next) > 0 && next[0] == ':' {
			key := literal
			if trace {
				var err error
				if key, err = maskLiteral(literal, mask); err != nil {
					return nil, err
				}
			}
			out = append(out, key...)
			value := bytes.TrimLeft(next[1:], " \t\r\n")
			keep = slices.Contains(ids, string(literal)) && len(value) > 0 && value[0] == '"'
			continue
		}
		masked, err := maskLiteral(literal, mask)
		if err != nil {
			return nil, err
		}
		if keep && (!trace || !bytes.Contains(masked, []byte("[email "))) {
			masked = literal
		}
		keep = false
		out = append(out, masked...)
	}
	return out, nil
}

// maskLiteral is a JSON string rewritten with mask.
func maskLiteral(literal []byte, mask func(string) string) ([]byte, error) {
	var value string
	if err := json.Unmarshal(literal, &value); err != nil {
		return nil, errMaskJSON
	}
	masked, err := json.Marshal(mask(value))
	if err != nil {
		return nil, errMaskJSON
	}
	return masked, nil
}
