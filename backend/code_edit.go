package main

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Changes one value in a Kubernetes or Terraform file and leaves every other character alone. When the text is not
// plain enough to be sure, nothing is changed and the reason is given.

// errNotHere means that this file does not hold the thing we look for.
var errNotHere = errors.New("not in this file")

var (
	codeValuePattern = regexp.MustCompile(`^[A-Za-z0-9._:/@-]{1,300}$`)
	yamlKeyPattern   = regexp.MustCompile(`^("[^"]+"|'[^']+'|[^\s:#"'\[\]{},&*!|>%@-][^:#]*?)\s*:(?:\s+(.*))?$`)
	tfAttribute      = regexp.MustCompile(`^("(?:[^"\\$%]|\\.)*"|\d+(?:\.\d+)?)[ \t]*(?:(?:#|//).*)?$`)
)

type yamlLine struct {
	at     int // the number of the line
	indent int
	text   string // without the indent, and with the dash of a list item taken out
	item   bool   // a list item starts here
	dash   int    // the indent of that dash
}

// yamlLines reads one document. Comments and empty lines are left out.
func yamlLines(lines []string, first int) ([]yamlLine, error) {
	out := []yamlLine{}
	for i, raw := range lines {
		text := strings.TrimLeft(strings.TrimRight(raw, " \r"), " ")
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if strings.HasPrefix(text, "\t") {
			return nil, errors.New("The file uses tabs, so it can't be changed safely.")
		}
		one := yamlLine{at: first + i, indent: len(strings.TrimRight(raw, " \r")) - len(text), text: text, dash: -1}
		for one.text == "-" || strings.HasPrefix(one.text, "- ") {
			if one.item {
				break // A list in a list is not something we change.
			}
			one.item, one.dash = true, one.indent
			rest := strings.TrimLeft(one.text[1:], " ")
			one.indent += len(one.text) - len(rest)
			one.text = rest
		}
		out = append(out, one)
	}
	return out, nil
}

// yamlChild finds a key directly under a block and gives the lines that belong to it.
func yamlChild(block []yamlLine, key string) (value string, line yamlLine, inside []yamlLine, err error) {
	if len(block) == 0 {
		return "", yamlLine{}, nil, errNotHere
	}
	indent, found := block[0].indent, -1
	for i, l := range block {
		if l.indent < indent {
			return "", yamlLine{}, nil, errors.New("The layout of the file is unusual, so it can't be changed safely.")
		}
		if l.indent != indent || l.item && i > 0 {
			continue
		}
		m := yamlKeyPattern.FindStringSubmatch(l.text)
		if m == nil || strings.Trim(m[1], `"'`) != key {
			continue
		}
		if found >= 0 {
			return "", yamlLine{}, nil, fmt.Errorf("%q stands twice in the file, so it can't be changed safely.", key)
		}
		found, value, line = i, m[2], l
	}
	if found < 0 {
		return "", yamlLine{}, nil, errNotHere
	}
	end := found + 1
	for end < len(block) && block[end].indent > indent {
		end++
	}
	return value, line, block[found+1 : end], nil
}

// yamlItem finds the item of a list whose "name" is the given one.
func yamlItem(list []yamlLine, name string) ([]yamlLine, error) {
	if len(list) == 0 || !list[0].item {
		return nil, errors.New("The list is not written with one line for each item, so it can't be changed safely.")
	}
	var found []yamlLine
	for from := 0; from < len(list); {
		to := from + 1
		for to < len(list) && (!list[to].item || list[to].dash != list[0].dash) {
			to++
		}
		if value, _, _, err := yamlChild(list[from:to], "name"); err == nil && plainYAML(value) == name {
			if found != nil {
				return nil, fmt.Errorf("The name %q stands twice in the file.", name)
			}
			found = list[from:to]
		}
		from = to
	}
	if found == nil {
		return nil, errNotHere
	}
	return found, nil
}

func plainYAML(value string) string {
	inner, _, _ := yamlScalar(value)
	return inner
}

// yamlScalar takes a plain or quoted value on one line, and says where its text stands in it.
func yamlScalar(value string) (inner string, from int, ok bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", 0, false
	}
	if q := value[0]; q == '"' || q == '\'' {
		end := strings.IndexByte(value[1:], q)
		if end < 0 {
			return "", 0, false
		}
		rest := strings.TrimSpace(value[end+2:])
		return value[1 : end+1], 1, rest == "" || strings.HasPrefix(rest, "#")
	}
	if strings.ContainsAny(value[:1], "&*!|>{[%@`") {
		return "", 0, false
	}
	if at := strings.Index(value, " #"); at >= 0 {
		value = strings.TrimSpace(value[:at])
	}
	return value, 0, true
}

// podPaths says where each kind of object keeps its containers.
var podPaths = map[string][]string{
	"Deployment": {"spec", "template", "spec"}, "StatefulSet": {"spec", "template", "spec"}, "DaemonSet": {"spec", "template", "spec"}, "ReplicaSet": {"spec", "template", "spec"},
	"Job": {"spec", "template", "spec"}, "CronJob": {"spec", "jobTemplate", "spec", "template", "spec"}, "Pod": {"spec"},
}

// changeContainerValue changes one value of one container. The new value is made from the old one.
func changeContainerValue(content, workload, container string, keys []string, change func(old string) (string, error)) (string, error) {
	if strings.Contains(content, "{{") || strings.Contains(content, "{%") || strings.Contains(content, "<%") {
		if !strings.Contains(content, workload) {
			return "", errNotHere
		}
		return "", errors.New("The file is a template, so its values are set somewhere else.")
	}
	lines := strings.Split(content, "\n")
	at, start, end := -1, 0, 0
	value := ""
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && !(lines[i] == "---" || strings.HasPrefix(lines[i], "--- ")) {
			continue
		}
		start, end = end, i+1
		doc, err := yamlLines(lines[start:i], start)
		if err != nil || len(doc) == 0 {
			continue
		}
		kind, _, _, _ := yamlChild(doc, "kind")
		steps, known := podPaths[plainYAML(kind)]
		_, _, meta, err := yamlChild(doc, "metadata")
		if !known || err != nil {
			continue
		}
		if name, _, _, err := yamlChild(meta, "name"); err != nil || plainYAML(name) != workload {
			continue
		}
		if at >= 0 {
			return "", fmt.Errorf("%q stands more than once in this file.", workload)
		}
		block := doc
		for _, step := range append(slices.Clone(steps), "containers") {
			if _, _, block, err = yamlChild(block, step); err != nil {
				return "", missingInFile(err, step)
			}
		}
		if block, err = yamlItem(block, container); err != nil {
			return "", missingInFile(err, "container "+container)
		}
		var line yamlLine
		for _, key := range keys {
			if value, line, block, err = yamlChild(block, key); err != nil {
				return "", missingInFile(err, strings.Join(keys, "."))
			}
		}
		if len(block) > 0 {
			return "", errors.New("The value stands on more than one line, so it can't be changed safely.")
		}
		at = line.at
	}
	if at < 0 {
		return "", errNotHere
	}
	old, _, ok := yamlScalar(value)
	if !ok {
		return "", errors.New("The value is not written in a plain way, so it can't be changed safely.")
	}
	changed, err := change(old)
	if err != nil {
		return "", err
	}
	if !codeValuePattern.MatchString(changed) || changed == old {
		return "", errors.New("The new value is the same, or it has unusual characters.")
	}
	// The value is the last thing on its line before a comment, so it is searched after the key.
	from := strings.LastIndex(lines[at], strings.TrimSpace(value))
	if from < 0 {
		return "", errors.New("The value could not be found again, so nothing was changed.")
	}
	place := strings.Index(lines[at][from:], old)
	lines[at] = lines[at][:from+place] + changed + lines[at][from+place+len(old):]
	return strings.Join(lines, "\n"), nil
}

func missingInFile(err error, what string) error {
	if errors.Is(err, errNotHere) {
		return fmt.Errorf("The file does not set %s, so there is nothing to change. Add it by hand.", what)
	}
	return err
}

// ---- Terraform ----

// hideTerraformText puts spaces in the place of texts, comments and heredocs, so only the structure is left.
func hideTerraformText(content string) (string, error) {
	out := []byte(content)
	hide := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(content); {
		rest := content[i:]
		switch {
		case rest[0] == '#' || strings.HasPrefix(rest, "//"):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			hide(i, i+end)
			i += end
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest, "*/")
			if end < 0 {
				return "", errors.New("a comment has no end")
			}
			hide(i, i+end+2)
			i += end + 2
		case strings.HasPrefix(rest, "<<"):
			m := heredocPattern.FindStringSubmatchIndex(rest)
			if m == nil {
				return "", errors.New("a long text is not clear")
			}
			end := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(rest[m[2]:m[3]]) + `[ \t]*\r?$`).FindStringIndex(rest[m[1]:])
			if end == nil {
				return "", errors.New("a long text has no end")
			}
			hide(i, i+m[1]+end[1])
			i += m[1] + end[1]
		case rest[0] == '"':
			end, err := terraformTextEnd(rest)
			if err != nil {
				return "", err
			}
			hide(i+1, i+end-1)
			i += end
		default:
			i++
		}
	}
	return string(out), nil
}

var heredocPattern = regexp.MustCompile(`^<<-?([A-Za-z_][A-Za-z0-9_-]*)[ \t]*\r?\n`)

// terraformTextEnd finds the end of a quoted text, which can hold ${ "other texts" }.
func terraformTextEnd(text string) (int, error) {
	for i := 1; i < len(text); i++ {
		switch {
		case text[i] == '\\':
			i++
		case text[i] == '\n':
			return 0, errors.New("a text has no end")
		case text[i] == '"':
			return i + 1, nil
		case strings.HasPrefix(text[i:], "${") || strings.HasPrefix(text[i:], "%{"):
			depth := 1
			for i += 2; i < len(text) && depth > 0; i++ {
				switch text[i] {
				case '{':
					depth++
				case '}':
					depth--
				case '"':
					n, err := terraformTextEnd(text[i:])
					if err != nil {
						return 0, err
					}
					i += n - 1
				}
			}
			i--
		}
	}
	return 0, errors.New("a text has no end")
}

type valueChange struct {
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
}

// changeTerraformValues changes plain values of one resource, such as aws_instance.web.
func changeTerraformValues(content, address string, changes []valueChange) (string, error) {
	kind, name, ok := strings.Cut(address, ".")
	if !ok || strings.ContainsAny(address, `[]" `) || strings.Contains(name, ".") {
		return "", errors.New("This resource comes from a module or from a list, so its value is set somewhere else.")
	}
	if !strings.Contains(content, name) || !strings.Contains(content, kind) {
		return "", errNotHere
	}
	shape, err := hideTerraformText(content)
	if err != nil {
		return "", errors.New("The file could not be read, because " + err.Error() + ".")
	}
	head := regexp.MustCompile(`(?m)^[ \t]*resource[ \t]+"` + regexp.QuoteMeta(kind) + `"[ \t]+"` + regexp.QuoteMeta(name) + `"[ \t]*\{`)
	from := -1
	for _, m := range head.FindAllStringIndex(content, -1) {
		if !strings.Contains(shape[m[0]:m[1]], "resource") {
			continue // It stands in a comment.
		}
		if from >= 0 {
			return "", errors.New("This resource stands twice in the file.")
		}
		from = m[1]
	}
	if from < 0 {
		return "", errNotHere
	}
	to, depth := -1, 1
	flat := []byte(shape) // The same text, without anything in inner blocks.
	for i := from; i < len(shape) && depth > 0; i++ {
		switch shape[i] {
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			depth--
			to = i
		}
		if depth > 1 && flat[i] != '\n' {
			flat[i] = ' '
		}
	}
	if depth > 0 || to < 0 {
		return "", errors.New("The file could not be read, because a block has no end.")
	}
	body := string(flat[from:to])
	if regexp.MustCompile(`(?m)^[ \t]*(count|for_each)[ \t]*=`).MatchString(body) {
		return "", errors.New("Terraform makes several copies of this resource, so one of them can't be changed alone.")
	}
	type edit struct {
		from, to int
		text     string
	}
	edits := []edit{}
	for _, c := range changes {
		if !codeValuePattern.MatchString(c.To) || c.From == c.To {
			return "", errors.New("The new value is the same, or it has unusual characters.")
		}
		found := regexp.MustCompile(`(?m)^[ \t]*`+regexp.QuoteMeta(c.Key)+`[ \t]*=[ \t]*`).FindAllStringIndex(body, -1)
		if len(found) != 1 {
			return "", fmt.Errorf("The file does not set %s for this resource, so there is nothing to change. Add it by hand.", c.Key)
		}
		start := from + found[0][1]
		line, _, _ := strings.Cut(content[start:], "\n")
		m := tfAttribute.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			return "", fmt.Errorf("%s is set by a variable or a calculation. Change it where that is set.", c.Key)
		}
		old := strings.Trim(m[1], `"`)
		if old != c.From {
			return "", fmt.Errorf("The code says %s = %s, but the file you compared says %s. Compare again with a new state file.", c.Key, old, c.From)
		}
		text := c.To
		if strings.HasPrefix(m[1], `"`) {
			text = `"` + text + `"`
		}
		edits = append(edits, edit{start, start + len(m[1]), text})
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.from - a.from })
	for _, e := range edits {
		content = content[:e.from] + e.text + content[e.to:]
	}
	return content, nil
}

// ---- which files ----

// codeFileAllowed keeps every change away from build files and hidden folders.
func codeFileAllowed(source, file string) bool {
	if file == "" || file != path.Clean(file) || strings.HasPrefix(file, "/") {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	base, end := path.Base(file), strings.ToLower(path.Ext(file))
	switch source {
	case helperCrash:
		return end == ".yaml" || end == ".yml"
	case helperTerraform:
		return end == ".tf"
	case helperPackage:
		return base == "package.json" || base == "package-lock.json"
	}
	return false
}

type changedLine struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// changedLines compares two texts that have the same number of lines.
func changedLines(file, before, after string) []changedLine {
	out := []changedLine{}
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	if len(a) != len(b) {
		return out
	}
	for i := range a {
		if a[i] != b[i] {
			out = append(out, changedLine{file, i + 1, strings.TrimRight(a[i], "\r"), strings.TrimRight(b[i], "\r")})
		}
	}
	return out
}
