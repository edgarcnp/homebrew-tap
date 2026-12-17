package placeholder

import "regexp"

var placeholderPattern = regexp.MustCompile("\\{([A-Za-z0-9_]+)\\}")

// SubstitutePlaceholders replaces declared tokens in one pass; substituted
// values are never rescanned.
func SubstitutePlaceholders(template string, values map[string]string) string {
	return placeholderPattern.ReplaceAllStringFunc(template, func(token string) string {
		key := token[1 : len(token)-1]
		if value, ok := values[key]; ok {
			return value
		}
		return token
	})
}

func HasPlaceholder(template string) bool {
	return placeholderPattern.MatchString(template)
}

// Placeholders returns the token names in template, in order.
func Placeholders(template string) []string {
	matches := placeholderPattern.FindAllStringSubmatch(template, -1)
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		names = append(names, match[1])
	}
	return names
}
