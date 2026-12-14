package arkea

import (
	"fmt"
	"regexp"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// SemanticAssertion is an interpretation of what a sentence says, not a
// declaration that the sentence is true. Explicit quantifiers and polarity are preserved.
type SemanticAssertion struct {
	Subject    string          `json:"subject"`
	Predicate  string          `json:"predicate"`
	Object     string          `json:"object"`
	Polarity   string          `json:"polarity"`
	Quantifier string          `json:"quantifier"`
	Modality   string          `json:"modality"`
	Value      per.ZyrionValue `json:"value"`
	Evidence   []string        `json:"evidence_cids,omitempty"`
}

// LanguageInterpretation separates successfully interpreted clauses from text
// that remains ambiguous or outside the interpreter's declared grammar.
type LanguageInterpretation struct {
	Language     string              `json:"language"`
	OriginalText string              `json:"original_text"`
	Assertions   []SemanticAssertion `json:"assertions"`
	Unresolved   []string            `json:"unresolved,omitempty"`
	Complete     bool                `json:"complete"`
	Interpreter  string              `json:"interpreter"`
}

// NaturalLanguageInterpreter is a replaceable RIE contract. Implementations
// must return semantic candidates, never silently assert factual truth.
type NaturalLanguageInterpreter interface {
	Interpret(text, language string, evidenceCIDs []string) (LanguageInterpretation, error)
}

// InterpretLanguage runs the bounded native interpreter. Unknown constructions
// are retained as unresolved text rather than guessed or discarded.
func InterpretLanguage(text, language string, evidenceCIDs []string) (LanguageInterpretation, error) {
	return InterpretWith(NativeLanguageInterpreter{}, text, language, evidenceCIDs)
}

// InterpretWith runs a selected RIE language engine behind the same semantic contract.
func InterpretWith(interpreter NaturalLanguageInterpreter, text, language string, evidenceCIDs []string) (LanguageInterpretation, error) {
	if interpreter == nil {
		return LanguageInterpretation{}, fmt.Errorf("arkea: language interpreter is required")
	}
	return interpreter.Interpret(text, language, evidenceCIDs)
}

// NativeLanguageInterpreter implements a deliberately small Spanish/English
// declarative grammar. It is a verified baseline, not a claim of unrestricted NLP.
type NativeLanguageInterpreter struct{}

var clausePattern = regexp.MustCompile(`(?i)^(.+?)\s+(is not related to|no se relaciona con|is related to|se relaciona con|is not a|no es un|no es una|is a|es un|es una|is not|no es|are|son|es|is|has|tiene|have|tienen|causes|causa)\s+(.+?)\.?$`)

func (NativeLanguageInterpreter) Interpret(text, language string, evidenceCIDs []string) (LanguageInterpretation, error) {
	if strings.TrimSpace(text) == "" {
		return LanguageInterpretation{}, fmt.Errorf("arkea: natural-language input is empty")
	}
	if len(text) > 65536 || len(evidenceCIDs) > 128 {
		return LanguageInterpretation{}, fmt.Errorf("arkea: language input exceeds its bounded size")
	}
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang != "es" && lang != "en" {
		return LanguageInterpretation{}, fmt.Errorf("arkea: native interpreter supports declared languages es and en")
	}
	for _, cid := range evidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return LanguageInterpretation{}, fmt.Errorf("arkea: empty evidence CID")
		}
	}
	result := LanguageInterpretation{
		Language: lang, OriginalText: text, Interpreter: "arkea-native-declarative-0.1",
	}
	sentences := splitSentences(text)
	if len(sentences) > 256 {
		return LanguageInterpretation{}, fmt.Errorf("arkea: language input contains too many clauses")
	}
	for _, sentence := range sentences {
		normalized := strings.TrimSpace(strings.Trim(sentence, " .!?\t\n"))
		if normalized == "" {
			continue
		}
		match := clausePattern.FindStringSubmatch(normalized)
		if len(match) != 4 {
			result.Unresolved = append(result.Unresolved, normalized)
			continue
		}
		subject := normalizeSemanticTerm(match[1])
		quantifier := "unspecified"
		for _, prefix := range []struct{ text, kind string }{
			{"all ", "universal"}, {"todos ", "universal"}, {"todas ", "universal"},
			{"some ", "existential"}, {"algunos ", "existential"}, {"algunas ", "existential"},
		} {
			if strings.HasPrefix(strings.ToLower(subject), prefix.text) {
				quantifier = prefix.kind
				subject = strings.TrimSpace(subject[len(prefix.text):])
				break
			}
		}
		verb := strings.ToLower(strings.TrimSpace(match[2]))
		object := normalizeSemanticTerm(match[3])
		if subject == "" || object == "" {
			result.Unresolved = append(result.Unresolved, normalized)
			continue
		}
		predicate := map[string]string{
			"is not related to": "related-to", "no se relaciona con": "related-to",
			"is related to": "related-to", "se relaciona con": "related-to",
			"is not a": "is-a", "no es un": "is-a", "no es una": "is-a",
			"is a": "is-a", "es un": "is-a", "es una": "is-a",
			"is not": "is", "no es": "is", "are": "is", "son": "is", "is": "is", "es": "is",
			"has": "has", "tiene": "has", "have": "has", "tienen": "has",
			"causes": "causes", "causa": "causes",
		}[verb]
		polarity := "positive"
		if strings.Contains(verb, "not") || strings.HasPrefix(verb, "no ") {
			polarity = "negative"
		}
		result.Assertions = append(result.Assertions, SemanticAssertion{
			Subject: subject, Predicate: predicate, Object: object,
			Polarity: polarity, Quantifier: quantifier, Modality: "asserted",
			Value: per.ZyrionIndeterminate, Evidence: append([]string(nil), evidenceCIDs...),
		})
	}
	result.Complete = len(result.Unresolved) == 0 && len(result.Assertions) > 0
	return result, nil
}

func splitSentences(text string) []string {
	return regexp.MustCompile(`[.!?]+\s*`).Split(strings.TrimSpace(text), -1)
}

func normalizeSemanticTerm(value string) string {
	value = strings.TrimSpace(strings.Trim(value, " ,;:"))
	fields := strings.Fields(value)
	return strings.Join(fields, " ")
}
