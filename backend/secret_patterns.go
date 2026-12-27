package main

import (
	"math"
	"regexp"
	"strings"
)

type secretPattern struct {
	ID, Name string
	Pattern  *regexp.Regexp
	Public   bool // a key of this kind is often meant to be public, so a person must look at it
}

// The patterns are written for this product. They follow the public formats of each provider.
var secretPatterns = []secretPattern{
	{"aws-access-key", "AWS access key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), false},
	{"github-token", "GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})\b`), false},
	{"gitlab-token", "GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}`), false},
	{"slack-token", "Slack token", regexp.MustCompile(`\bxox[abeprs]-[A-Za-z0-9\-]{10,}`), false},
	{"slack-webhook", "Slack webhook address", regexp.MustCompile(`https://hooks\.slack\.com/services/[A-Za-z0-9/]{20,}`), false},
	{"stripe-key", "Stripe secret key", regexp.MustCompile(`\b[rs]k_live_[A-Za-z0-9]{16,}`), false},
	{"openai-key", "OpenAI key", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_\-]{32,}`), false},
	{"anthropic-key", "Anthropic key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{24,}`), false},
	{"sendgrid-key", "SendGrid key", regexp.MustCompile(`\bSG\.[A-Za-z0-9_\-]{16,}\.[A-Za-z0-9_\-]{16,}`), false},
	{"npm-token", "npm token", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`), false},
	{"google-key", "Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`), true},
	{"private-key", "Private key", regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP )?PRIVATE KEY(?: BLOCK)?-----[A-Za-z0-9+/=\s\\n]*`), false},
	{"database-address", "Database address with a password", regexp.MustCompile(`\b(?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|amqp)://[^:\s/"']+:[^@\s"']{4,}@[^\s"']+`), false},
}

var (
	secretAssignPattern = regexp.MustCompile(`(?i)(?:^|[^a-z])([a-z0-9_\-.]{0,40}(?:password|passwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key))["']?\s*(?::=|=>|[:=])\s*["']([^"'\s]{8,200})["']`)
	secretSamplePattern = regexp.MustCompile(`(?i)(example|sample|placeholder|change[-_]?me|your[-_]|xxxx|\*\*\*|dummy|fake|test[-_]?only|redacted|<[^>]+>|\$\{|\{\{|process\.env|os\.environ|getenv|^\$|^env[.:(])`)
)

var (
	settingNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)
	plainWordPattern   = regexp.MustCompile(`^[A-Za-z_\-]+$`)
)

// onlyAName is true for the name of a setting, and for a choice in code such as: kind ? "API_KEY" : "prometheus".
func onlyAName(text string, nameAt int, value string) bool {
	before := strings.TrimRight(text[max(0, nameAt-8):nameAt], " \"'")
	return settingNamePattern.MatchString(value) || (strings.HasSuffix(before, "?") && plainWordPattern.MatchString(value))
}

// A database on the reader's own computer with an obvious password is a sample, as in most setup guides.
var localSamplePattern = regexp.MustCompile(`(?i)://[^:/@]+:(?:pass(?:word)?|postgres|root|admin|secret|user|mysql|guest)@(?:localhost|127\.0\.0\.1|\[::1\]|db|postgres|mysql|redis|database)(?:[:/?]|$)`)

type foundSecret struct {
	Rule, Name string
	Start, End int
	Value      string
	Sure       bool
}

// findSecrets returns saved keys in one text. Sample values and references to a setting are left out.
func findSecrets(text string) []foundSecret {
	out := []foundSecret{}
	overlaps := func(start, end int) bool {
		for _, f := range out {
			if start < f.End && f.Start < end {
				return true
			}
		}
		return false
	}
	for _, p := range secretPatterns {
		for _, at := range p.Pattern.FindAllStringIndex(text, -1) {
			value := text[at[0]:at[1]]
			if overlaps(at[0], at[1]) || secretSamplePattern.MatchString(value) || localSamplePattern.MatchString(value) {
				continue
			}
			out = append(out, foundSecret{p.ID, p.Name, at[0], at[1], value, !p.Public})
		}
	}
	for _, at := range secretAssignPattern.FindAllStringSubmatchIndex(text, -1) {
		value := text[at[4]:at[5]]
		if overlaps(at[4], at[5]) || secretSamplePattern.MatchString(value) || randomness(value) < 3 || onlyAName(text, at[2], value) {
			continue
		}
		out = append(out, foundSecret{"saved-password", "Password or key in the code", at[4], at[5], value, false})
	}
	return out
}

// randomness is the Shannon entropy per character. A word has little of it, a real key has much.
func randomness(value string) float64 {
	counts := map[rune]float64{}
	for _, c := range value {
		counts[c]++
	}
	sum, n := 0.0, float64(len([]rune(value)))
	for _, c := range counts {
		sum -= c / n * math.Log2(c/n)
	}
	return sum
}

// hiddenSecret keeps only the last 4 characters. A short value is hidden in full.
func hiddenSecret(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "-----BEGIN") || strings.Contains(value, "://") || len(value) < 12 {
		return "••••••••"
	}
	return "••••••••" + value[len(value)-4:]
}

func maskSecrets(text string) string {
	found := findSecrets(text)
	for len(found) > 0 {
		last := 0
		for i := range found {
			if found[i].Start > found[last].Start {
				last = i
			}
		}
		text = text[:found[last].Start] + hiddenSecret(found[last].Value) + text[found[last].End:]
		found = append(found[:last], found[last+1:]...)
	}
	return text
}
