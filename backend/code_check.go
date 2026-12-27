package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The code check reads an archive as a stream. Nothing is unpacked to disk and nothing from the repository
// is ever run, so links, strange paths and build scripts inside it have no effect.

const (
	codeMostFiles   = 30_000
	codeMostBytes   = 400 << 20
	codeLargestFile = 2 << 20
)

type repoFacts struct {
	Languages  []string `json:"languages"`
	Frameworks []string `json:"frameworks"`
	Packages   []string `json:"package_files"`
	APIs       []string `json:"api_files"`
	Files      int      `json:"files"`
}

type codeRule struct {
	ID, Title, Severity, State, CWE, Why, Fix string
	Part                                      string // code or config
	Files                                     func(p string) bool
	Match                                     *regexp.Regexp
	Unless                                    *regexp.Regexp // the same line shows that it is safe
	Whole                                     bool           // look at the whole file, not at each line
}

func files(endings ...string) func(string) bool {
	return func(p string) bool {
		return slices.ContainsFunc(endings, func(end string) bool { return strings.HasSuffix(p, end) })
	}
}

var (
	isGo     = files(".go")
	isPython = files(".py")
	isScript = files(".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".vue", ".svelte")
	isAIFile = files(".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".py")
	isDocker = func(p string) bool {
		base := path.Base(p)
		return base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || strings.HasSuffix(base, ".dockerfile")
	}
	isTF      = files(".tf")
	isYAML    = files(".yaml", ".yml")
	isAction  = func(p string) bool { return strings.Contains(p, ".github/workflows/") && isYAML(p) }
	isCompose = func(p string) bool { return strings.Contains(path.Base(p), "compose") && isYAML(p) }
	rx        = regexp.MustCompile
)

// codeRules are our own rules, so no licence of another rule set applies.
var codeRules = []codeRule{
	// Go
	{"go.sql-text", "User text can become part of a database command", "high", findingReview, "CWE-89", "If any part comes from a person, they can read or change other data.", "Use placeholders ($1, ?) and pass the values as arguments.", "code", isGo, rx(`\.(?:Query|QueryRow|Exec|QueryContext|QueryRowContext|ExecContext)\([^)]*(?:"\s*\+\s*[a-zA-Z_]|fmt\.Sprintf\([^)]*(?i:select|insert|update|delete|where)[^)]*%[sv])`), nil, false},
	{"go.shell", "A shell runs text that is put together", "high", findingReview, "CWE-78", "If any part comes from a person, they can run their own command on the server.", "Call the program directly with separate arguments, without sh -c.", "code", isGo, rx(`exec\.Command(?:Context)?\((?:ctx,\s*|[a-zA-Z.]+\(\),\s*)?"(?:sh|bash|cmd)",\s*"(?:-c|/C)",\s*(?:[a-zA-Z_][\w.\[\]]*\s*[,)+]|"[^"]*"\s*\+|fmt\.Sprintf)`), nil, false},
	{"go.no-certificate-check", "The certificate of the other side is not checked", "high", findingProven, "CWE-295", "Someone between the two servers can read and change everything.", "Remove InsecureSkipVerify. For a private certificate, add its issuer to RootCAs.", "code", isGo, rx(`InsecureSkipVerify:\s*true`), nil, false},
	{"go.weak-random", "A secret value is made with a predictable random source", "medium", findingReview, "CWE-338", "The next value can be guessed.", "Use crypto/rand.", "code", isGo, rx(`(?i)(?:token|secret|password|session|otp|code)\w*\s*:?=\s*[^/]*\b(?:rand\.(?:Int|Intn|Int63|Uint32))\(`), nil, false},
	// Python
	{"py.shell", "A shell runs text that is put together", "high", findingReview, "CWE-78", "If any part comes from a person, they can run their own command on the server.", "Pass a list of arguments and leave out shell=True.", "code", isPython, rx(`(?:subprocess\.\w+\(\s*(?:f["']|[a-zA-Z_]\w*\b|["'][^"']*["']\s*(?:%|\+|\.format)).*shell\s*=\s*True|os\.(?:system|popen)\(\s*(?:f(?:"[^"]*\{|'[^']*\{)|[a-zA-Z_]\w*\s*[),+%]|["'][^"']*["']\s*(?:%|\+|\.format)))`), nil, false},
	{"py.sql-text", "User text can become part of a database command", "high", findingReview, "CWE-89", "If any part comes from a person, they can read or change other data.", "Pass the values as the second argument of execute().", "code", isPython, rx(`\.execute(?:many)?\(\s*(?:f(?:"[^"]*\{|'[^']*\{)|["'][^"']*["']\s*(?:%\s*[\w(]|\+|\.format\())`), nil, false},
	{"py.unsafe-load", "Data from outside is loaded in an unsafe way", "high", findingReview, "CWE-502", "Special data can run code while it is loaded.", "Use yaml.safe_load, or JSON in place of pickle.", "code", isPython, rx(`\b(?:pickle|cPickle|dill)\.loads?\(|yaml\.load\(`), rx(`SafeLoader|CSafeLoader`), false},
	{"py.eval", "Text is run as code", "high", findingReview, "CWE-95", "If the text comes from a person, they can run anything.", "Use ast.literal_eval or a fixed list of allowed actions.", "code", isPython, rx(`(?:^|[^\w.])(?:eval|exec)\(\s*[a-zA-Z_]`), rx(`\.choices\[0\]`), false}, // ai.answer-runs reports it
	{"py.debug", "The web server runs in debug mode", "high", findingProven, "CWE-489", "The debug page lets a visitor run code on the server.", "Turn debug off. Read it from a setting that is off on a live site.", "code", isPython, rx(`\.run\([^)]*debug\s*=\s*True|^DEBUG\s*=\s*True`), nil, false},
	{"py.no-certificate-check", "The certificate of the other side is not checked", "high", findingProven, "CWE-295", "Someone between the two servers can read and change everything.", "Remove verify=False.", "code", isPython, rx(`requests\.\w+\([^)]*verify\s*=\s*False`), nil, false},
	// JavaScript and TypeScript
	{"js.sql-text", "User text can become part of a database command", "high", findingReview, "CWE-89", "If any part comes from a person, they can read or change other data.", "Use placeholders and pass the values separately.", "code", isScript, rx("(?i)\\.(?:query|execute|raw)\\(\\s*(?:`[^`]*\\b(?:select|insert|update|delete)\\b[^`]*\\$\\{|[\"'][^\"']*\\b(?:select|insert|update|delete)\\b[^\"']*[\"']\\s*\\+)"), nil, false},
	{"js.shell", "A shell runs text that is put together", "high", findingReview, "CWE-78", "If any part comes from a person, they can run their own command on the server.", "Use execFile or spawn with separate arguments.", "code", isScript, rx("\\b(?:child_process\\.)?exec(?:Sync)?\\(\\s*(?:`[^`]*\\$\\{|[\"'][^\"']*[\"']\\s*\\+)"), nil, false},
	{"js.eval", "Text is run as code", "high", findingReview, "CWE-95", "If the text comes from a person, they can run anything.", "Use JSON.parse or a fixed list of allowed actions.", "code", isScript, rx(`(?:^|[^\w.])(?:eval\(\s*[a-zA-Z_]|new Function\(\s*[a-zA-Z_])`), rx(`\.choices\[0\]`), false}, // ai.answer-runs reports it
	{"js.raw-html", "Text is put into the page as HTML", "medium", findingReview, "CWE-79", "If the text comes from a person, their script runs for everyone who opens the page.", "Show it as plain text, or clean it with DOMPurify first.", "code", isScript, rx(`dangerouslySetInnerHTML=\{\{\s*__html:\s*[a-zA-Z_]|\.(?:innerHTML|outerHTML)\s*\+?=\s*(?:[a-zA-Z_]|["'` + "`" + `][^"'` + "`" + `]*(?:["']\s*\+|\$\{))|document\.write\(\s*[a-zA-Z_]|v-html=`), rx(`(?i)sanitize|purify|escapeHtml|JSON\.stringify`), false},
	{"js.no-certificate-check", "The certificate of the other side is not checked", "high", findingProven, "CWE-295", "Someone between the two servers can read and change everything.", "Remove this setting. For a private certificate, add its issuer to ca.", "code", isScript, rx(`rejectUnauthorized:\s*false|NODE_TLS_REJECT_UNAUTHORIZED\s*=\s*["']?0`), nil, false},
	{"js.open-redirect", "A visitor can be sent to any address", "medium", findingReview, "CWE-601", "A link to your site can end on a fake sign-in page.", "Allow only paths on your own site or a fixed list.", "code", isScript, rx(`\.redirect\(\s*(?:\d+,\s*)?req\.(?:query|body|params)`), nil, false},
	{"js.any-site-signed-in", "Any other site may read answers for a signed-in visitor", "high", findingReview, "CWE-942", "A hostile page can read the data of your visitors.", "Give cors() a fixed list of your own sites.", "code", isScript, rx(`origin:\s*true[^}]*credentials:\s*true|credentials:\s*true[^}]*origin:\s*true`), nil, true},
	{"js.weak-random", "A secret value is made with a predictable random source", "medium", findingReview, "CWE-338", "The next value can be guessed.", "Use crypto.randomBytes or crypto.randomUUID.", "code", isScript, rx(`(?i)(?:token|secret|password|session|otp)\w*\s*[:=][^/;]*Math\.random\(`), nil, false},
	{"js.unchecked-token", "A sign-in token is read without checking its signature", "high", findingReview, "CWE-347", "Anyone can write their own token and be another person.", "Use jwt.verify with a fixed algorithm list.", "code", isScript, rx(`algorithms:\s*\[[^\]]*["']none["']|jwt\.decode\([^)]*req\.`), nil, false},
	// AI features inside the app. The answer of a model is text from outside: a visitor can steer it.
	{"ai.answer-runs", "The answer of an AI model is run as code", "critical", findingReview, "CWE-94", "A visitor can ask the model for an answer that runs their own code on your server.", "Never run the answer. Ask for one of a fixed list of actions and check it before you act.", "code", isAIFile, rx(`(?:\b(?:eval|exec|execSync|new Function|os\.system|subprocess\.\w+)\(\s*[^)]*\b(?:completion|ai_?response|llm_?(?:response|output|answer)|model_?(?:output|answer))\w*|\b(?:eval|exec|os\.system)\([^)]*\.choices\[0\])`), nil, false},
	{"ai.key-in-browser", "The key of an AI service is sent to the browser", "high", findingProven, "CWE-522", "Every visitor can copy the key and use it on your bill.", "Call the AI service from your server, and let the browser call only your server.", "code", isScript, rx(`dangerouslyAllowBrowser:\s*true`), nil, false},
	{"ai.user-text-in-rules", "Text of a visitor becomes part of the rules for an AI model", "medium", findingReview, "CWE-1427", "A visitor can write new rules and make the model ignore yours.", "Keep the rules fixed. Send the text of the visitor as its own user message.", "code", isAIFile, rx("(?:role[\"']?\\s*:\\s*[\"']system[\"']\\s*,\\s*[\"']?content[\"']?\\s*:\\s*|\\bsystem_?(?:prompt|instruction)\\w*\\s*[:=]\\s*)(?:`[^`]*\\$\\{\\s*(?:req|request|user|input|body|query)\\b|f[\"'][^\"']*\\{\\s*(?:req|request|user|input|body|query)\\b|[\"'][^\"']*[\"']\\s*\\+\\s*(?:req|request|user|input|body|query)\\w*)"), nil, false},
	// Settings
	{"docker.root", "The container runs as the main administrator", "medium", findingProven, "CWE-250", "If the program is broken into, the attacker has full rights in the container.", "Add a user and a USER line before the start command.", "config", isDocker, nil, nil, true},
	{"docker.secret", "A key is saved in the image", "high", findingReview, "CWE-798", "Everyone who can get the image can read the key.", "Give the key when the container starts, not in the Dockerfile.", "config", isDocker, rx(`(?i)^\s*(?:ENV|ARG)\s+\w*(?:PASSWORD|SECRET|TOKEN|API_KEY|PRIVATE_KEY)\w*[= ]\s*["']?[^\s"'$]{6,}`), rx(`(?i)change-?me|example|placeholder|dummy`), false},
	{"k8s.privileged", "A container has full rights on its machine", "high", findingProven, "CWE-250", "A break-in reaches every other container on the machine.", "Remove privileged: true and add only the single right that is needed.", "config", isYAML, rx(`^\s*-?\s*privileged:\s*true\b`), nil, false},
	{"k8s.host", "A container shares the network or processes of its machine", "high", findingProven, "CWE-653", "It can see traffic and processes of other programs.", "Remove hostNetwork, hostPID and hostIPC.", "config", isYAML, rx(`^\s*(?:hostNetwork|hostPID|hostIPC):\s*true\b`), nil, false},
	{"k8s.more-rights", "A program may give itself more rights", "medium", findingProven, "CWE-250", "A small weakness can become full control of the container.", "Set allowPrivilegeEscalation: false.", "config", isYAML, rx(`^\s*allowPrivilegeEscalation:\s*true\b`), nil, false},
	{"docker.engine-access", "A container can control the Docker engine", "high", findingProven, "CWE-250", "The container can start others with full rights.", "Don't mount docker.sock.", "config", isYAML, rx(`/var/run/docker\.sock`), nil, false},
	{"tf.open-port", "A management or database port is open to the whole internet", "high", findingProven, "CWE-284", "Anyone can try to sign in to it.", "Allow only the address ranges of your office or VPN.", "config", isTF, rx(`(?s)ingress\s*\{[^}]*from_port\s*=\s*(?:22|3389|3306|5432|6379|27017|9200|0)\b[^}]*cidr_blocks\s*=\s*\[[^\]]*"0\.0\.0\.0/0"[^}]*\}`), nil, true},
	{"tf.public-storage", "Files in cloud storage are public", "high", findingProven, "CWE-732", "Anyone can read them.", "Use a private bucket and share single files with links that end.", "config", isTF, rx(`acl\s*=\s*"public-read(?:-write)?"|block_public_acls\s*=\s*false`), nil, false},
	{"tf.public-database", "The database has a public address", "high", findingProven, "CWE-284", "Anyone can try to sign in to it.", "Set publicly_accessible = false.", "config", isTF, rx(`publicly_accessible\s*=\s*true`), nil, false},
	{"tf.not-encrypted", "Saved data is not encrypted", "medium", findingProven, "CWE-311", "A copy of the disk can be read by whoever gets it.", "Turn encryption on. For an existing disk, make an encrypted copy.", "config", isTF, rx(`(?:storage_encrypted|encrypted)\s*=\s*false`), nil, false},
	{"tf.all-rights", "A cloud role may do everything", "high", findingReview, "CWE-250", "One leaked key gives control of the whole account.", "List only the actions and resources that are needed.", "config", isTF, rx(`(?s)(?:"?Action"?|actions)\s*[=:]\s*\[?\s*"\*".{0,200}?(?:"?Resource"?|resources)\s*[=:]\s*\[?\s*"\*"`), nil, true},
	{"ci.untrusted-code", "A build with keys runs code from strangers", "critical", findingReview, "CWE-829", "Anyone who opens a pull request can read the keys of the repository.", "Use pull_request, or don't check out the code of the pull request.", "config", isAction, rx(`(?s)pull_request_target.*github\.event\.pull_request\.head\.(?:sha|ref)`), nil, true},
	{"ci.untrusted-text", "The title or text of a pull request can run commands", "high", findingReview, "CWE-78", "The text is put into the script before it runs.", "Put the value in env: and use \"$NAME\" in the script.", "config", isAction, rx(`(?s)run:\s*(?:\|[^\n]*\n(?:\s{6,}[^\n]*\n)*?\s{6,})?[^\n]*\$\{\{\s*github\.event\.(?:issue|pull_request|comment|review|head_commit)\.(?:title|body|message|head\.ref)`), nil, true},
	{"compose.default-password", "A service starts with a simple password", "medium", findingReview, "CWE-1392", "The password is easy to guess.", "Read the password from a setting that is not in the repository.", "config", isCompose, rx(`(?i)(?:PASSWORD|SECRET)\w*["']?\s*[:=]\s*["']?(?:password|admin|root|secret|postgres|123456)["']?\s*$`), nil, false},
}

var skippedFolders = []string{"node_modules/", "vendor/", ".git/", "dist/", "build/", ".next/", "third_party/", "testdata/", "__pycache__/", "site-packages/"}

func inSkippedFolder(p string) bool {
	return slices.ContainsFunc(skippedFolders, func(f string) bool { return strings.HasPrefix(p, f) || strings.Contains(p, "/"+f) })
}

var testFilePattern = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|spec|fixtures?|mocks?|examples?|e2e)/|(_test\.go|\.test\.[a-z]+|\.spec\.[a-z]+|(^|/)test_[^/]+\.py)$`)

// commentOnly reports whether a line holds no code.
func commentOnly(line string) bool {
	line = strings.TrimSpace(line)
	return slices.ContainsFunc([]string{"//", "#", "*", "/*", "<!--", "--"}, func(start string) bool { return strings.HasPrefix(line, start) })
}

func runCodeCheck(ctx context.Context, job checkJob, out *checkOut) error {
	file, err := os.Open(job.Archive)
	if err != nil {
		return errors.New("The code could not be opened.")
	}
	defer func() { _ = file.Close() }()
	return readCodeArchive(ctx, file, job, out)
}

func readCodeArchive(ctx context.Context, in io.Reader, job checkJob, out *checkOut) error {
	unzipped, err := gzip.NewReader(in)
	if err != nil {
		return errors.New("The code archive is damaged.")
	}
	limited := &io.LimitedReader{R: unzipped, N: codeMostBytes}
	archive := tar.NewReader(limited)
	facts := &repoFacts{}
	large, binary, stopped := []string{}, 0, ""
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		head, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if limited.N <= 0 {
				stopped = "The repository is larger than 400 MB. The rest was not read."
				break
			}
			return errors.New("The code archive is damaged.")
		}
		if head.Typeflag != tar.TypeReg {
			continue
		}
		// GitHub puts everything in one top folder.
		_, name, ok := strings.Cut(path.Clean(head.Name), "/")
		if !ok || strings.HasPrefix(name, "..") || !job.Target.allowedPath(name) {
			continue
		}
		facts.Files++
		if facts.Files > codeMostFiles {
			stopped = fmt.Sprintf("The repository has more than %d files. The rest was not read.", codeMostFiles)
			break
		}
		if facts.Files%200 == 1 {
			out.progress(min(85, 10+facts.Files/40), fmt.Sprintf("Reading file %d", facts.Files))
		}
		if inSkippedFolder(name) {
			continue
		}
		noteRepoFile(facts, name)
		if head.Size > codeLargestFile {
			large = append(large, name)
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(archive, codeLargestFile))
		if err != nil {
			return errors.New("The code archive is damaged.")
		}
		if slices.Contains(raw[:min(len(raw), 8000)], 0) || !utf8.Valid(raw) {
			binary++
			continue
		}
		text := string(raw)
		noteFrameworks(facts, name, text)
		checkCodeText(name, text, out)
	}
	if job.History != "" {
		out.progress(88, "Reading earlier changes")
		checkHistory(job.History, out)
		out.checked("Saved keys in the latest changes of the main branch")
	} else {
		out.missed("Saved keys in earlier changes. The history could not be read.")
	}
	sortFacts(facts)
	out.write(checkLine{Type: "facts", Detected: facts})
	out.checked(fmt.Sprintf("%d files: weak code in Go, Python, JavaScript and TypeScript, saved keys, and Docker, Kubernetes, Terraform and GitHub Actions settings", facts.Files))
	if stopped != "" {
		out.missed(stopped)
	}
	if len(large) > 0 {
		out.skipped(fmt.Sprintf("%d files over 2 MB, for example %s. Package files among them are read by the package check.", len(large), large[0]))
	}
	if binary > 0 {
		out.skipped(fmt.Sprintf("%d files that hold no text.", binary))
	}
	other := []string{}
	for _, language := range facts.Languages {
		if !slices.Contains([]string{"Go", "Python", "JavaScript", "TypeScript"}, language) {
			other = append(other, language)
		}
	}
	if len(other) > 0 {
		out.skipped("Weak code in " + strings.Join(other, ", ") + ". Only saved keys were looked for there.")
	}
	return nil
}

func checkCodeText(name, text string, out *checkOut) {
	lines := strings.Split(text, "\n")
	test := testFilePattern.MatchString(name)
	document := files(".md", ".mdx", ".rst", ".txt")(strings.ToLower(name))
	if !strings.HasSuffix(name, ".lock") && !strings.HasSuffix(name, "-lock.json") && !strings.HasSuffix(name, ".sum") {
		reportCodeSecrets(name, text, test || document, out)
	}
	if document {
		return
	}
	add := func(rule codeRule, line int, proof string) {
		severity, state := rule.Severity, rule.State
		if test {
			// Test code does not run for visitors. It stays in the list, lower down.
			severity, state = "low", findingReview
		}
		out.finding(checkFinding{Part: rule.Part, Rule: rule.ID, Title: rule.Title, Severity: severity, State: state, File: name, Line: line, Proof: strings.TrimSpace(proof), Why: rule.Why, Fix: rule.Fix, CWE: rule.CWE, Print: shortPrint(strings.Join(strings.Fields(proof), " "))})
	}
	for _, rule := range codeRules {
		if !rule.Files(name) {
			continue
		}
		if rule.ID == "docker.root" {
			if line, last := dockerRunsAsRoot(lines); line > 0 {
				add(rule, line, last)
			}
			continue
		}
		if rule.Whole {
			for _, at := range rule.Match.FindAllStringIndex(text, -1) {
				line := 1 + strings.Count(text[:at[0]], "\n")
				if !commentOnly(lines[line-1]) {
					proof := text[at[0]:at[1]]
					add(rule, line, proof[:min(len(proof), 400)])
				}
			}
			continue
		}
		for i, line := range lines {
			if len(line) > 5000 || commentOnly(line) || !rule.Match.MatchString(line) || (rule.Unless != nil && rule.Unless.MatchString(line)) || strings.Contains(line, "opstrellis:ignore "+rule.ID) || (strings.HasSuffix(rule.ID, ".sql-text") && joinsOnlyFixedText(text, line, isPython(name))) {
				continue
			}
			add(rule, i+1, line)
		}
	}
}

var (
	joinedPattern     = rx("\\$\\{([^}]*)\\}|\\+\\s*([A-Za-z_][\\w.]*[(\\[]?)")
	joinedInPython    = rx("\\$\\{([^}]*)\\}|\\{([^}]*)\\}|\\+\\s*([A-Za-z_][\\w.]*[(\\[]?)")
	plainNamePattern  = rx(`^[A-Za-z_]\w*$`)
	formatTextPattern = rx(`Sprintf|\.format\(|["']\s*%\s*[\w(]`)
)

const fixedText = "(?:'[^'\\\\\n]*'|\"[^\"\\\\\n]*\"|`[^`$\\n]*`)"

// joinsOnlyFixedText is true when each name joined into the text only ever holds text written in this file, such as
// a list of columns. Every other use of the name (a parameter, a second value) keeps the finding, so in doubt it stays.
func joinsOnlyFixedText(text, line string, python bool) bool {
	if formatTextPattern.MatchString(line) || strings.Count(line, "(") != strings.Count(line, ")") || strings.Count(line, "`")%2 != 0 {
		return false
	}
	pattern := joinedPattern
	if python {
		pattern = joinedInPython
	}
	joined := pattern.FindAllStringSubmatch(line, -1)
	for _, found := range joined {
		name := strings.TrimSpace(strings.Join(found[1:], ""))
		if !plainNamePattern.MatchString(name) || !alwaysFixed(text, name) {
			return false
		}
	}
	return len(joined) > 0
}

func alwaysFixed(text, name string) bool {
	fixed := rx(`(?m)^\s*(?:(?:const|let|var|final|static|private)\s+)*` + name + `\s*:?=\s*(?:` + fixedText + `|[^?\n]*\?\s*` + fixedText + `\s*:\s*` + fixedText + `)\s*;?\s*$`)
	given := len(fixed.FindAllStringIndex(text, -1))
	used := len(rx(`(?:\$\{|\{|\+\s*)`+name+`\s*(?:\}|\+|\)|,\s*[^\s=])`).FindAllStringIndex(text, -1))
	unpacked := rx(`\{[^{}\n]*\b` + name + `\b[^{}\n]*\}\s*[=:)]`).MatchString(text) // const { name } = request.query
	return given > 0 && !unpacked && given+used == len(rx(`\b`+name+`\b`).FindAllStringIndex(text, -1))
}

func reportCodeSecrets(name, text string, quiet bool, out *checkOut) {
	if !quiet {
		reportSecrets(name, text, "code", out)
		return
	}
	for _, s := range findSecrets(text) {
		if !s.Sure {
			continue // a made-up password in a test or document
		}
		out.finding(checkFinding{Part: "secret", Rule: "secret." + s.Rule, Title: s.Name + " saved in a test or document", Severity: "medium", State: findingReview, File: name, Line: 1 + strings.Count(text[:s.Start], "\n"), Print: shortPrint(s.Value), CWE: "CWE-798",
			Proof: s.Name + " " + hiddenSecret(s.Value), Why: "It looks like a real key. It was not tried against the real service.", Fix: "If it is real, replace it at its provider. If not, write a clear sample value like EXAMPLE."})
	}
}

// dockerRunsAsRoot looks at the last stage only, because the earlier ones are not in the image.
func dockerRunsAsRoot(lines []string) (int, string) {
	from, user, start := 0, "", ""
	for i, line := range lines {
		words := strings.Fields(line)
		if len(words) < 2 {
			continue
		}
		switch strings.ToUpper(words[0]) {
		case "FROM":
			from, user, start = i+1, "", words[1]
		case "USER":
			user = words[1]
		}
	}
	name, _, _ := strings.Cut(user, ":")
	if from == 0 || (user != "" && name != "root" && name != "0") || strings.Contains(start, "nonroot") || strings.Contains(start, "rootless") {
		return 0, ""
	}
	return from, lines[from-1]
}

// checkHistory looks for keys in lines that earlier commits added. Each part starts with "### commit file".
func checkHistory(history string, out *checkOut) {
	for _, part := range strings.Split(history, "\n### ")[1:] {
		head, body, _ := strings.Cut(part, "\n")
		commit, name, _ := strings.Cut(head, " ")
		if inSkippedFolder(name) || testFilePattern.MatchString(name) {
			continue
		}
		for _, s := range findSecrets(body) {
			if !s.Sure {
				continue
			}
			out.finding(checkFinding{Part: "secret", Rule: "secret." + s.Rule, Title: s.Name + " saved in the code or its history", Severity: "critical", State: findingProven, File: name, Print: shortPrint(s.Value), CWE: "CWE-798",
				Proof: s.Name + " " + hiddenSecret(s.Value) + " in commit " + commit[:min(8, len(commit))], Why: "Deleting the line is not enough. Everyone with a copy of the repository still has the key.", Fix: "Replace the key at its provider. After that the old one is harmless."})
		}
	}
}

func shortPrint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

var languageNames = map[string]string{".go": "Go", ".py": "Python", ".js": "JavaScript", ".jsx": "JavaScript", ".mjs": "JavaScript", ".ts": "TypeScript", ".tsx": "TypeScript", ".java": "Java", ".kt": "Kotlin", ".rb": "Ruby", ".php": "PHP", ".cs": "C#", ".rs": "Rust", ".swift": "Swift", ".c": "C", ".cpp": "C++"}

var packageFileNames = []string{"package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "go.mod", "requirements.txt", "poetry.lock", "Pipfile.lock", "pom.xml", "build.gradle", "Gemfile.lock", "composer.lock", "Cargo.lock"}

func addOnce(list []string, value string, most int) []string {
	if len(list) >= most || slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}

func noteRepoFile(facts *repoFacts, name string) {
	if language := languageNames[strings.ToLower(path.Ext(name))]; language != "" {
		facts.Languages = addOnce(facts.Languages, language, 20)
	}
	if slices.Contains(packageFileNames, path.Base(name)) {
		facts.Packages = addOnce(facts.Packages, name, 30)
	}
	if apiFilePattern.MatchString("/"+name) || strings.HasSuffix(name, ".graphql") || strings.HasSuffix(name, ".proto") {
		facts.APIs = addOnce(facts.APIs, name, 30)
	}
}

var frameworkWords = []struct{ File, Word, Name string }{
	{"package.json", `"next"`, "Next.js"}, {"package.json", `"react"`, "React"}, {"package.json", `"vue"`, "Vue"}, {"package.json", `"@angular/core"`, "Angular"},
	{"package.json", `"express"`, "Express"}, {"package.json", `"@nestjs/core"`, "NestJS"}, {"go.mod", "gin-gonic/gin", "Gin"}, {"go.mod", "labstack/echo", "Echo"},
	{"requirements.txt", "django", "Django"}, {"requirements.txt", "flask", "Flask"}, {"requirements.txt", "fastapi", "FastAPI"}, {"pom.xml", "spring-boot", "Spring Boot"}, {"Gemfile.lock", "rails (", "Rails"},
}

func noteFrameworks(facts *repoFacts, name, text string) {
	for _, f := range frameworkWords {
		if path.Base(name) == f.File && strings.Contains(strings.ToLower(text), strings.ToLower(f.Word)) {
			facts.Frameworks = addOnce(facts.Frameworks, f.Name, 20)
		}
	}
}

func sortFacts(facts *repoFacts) {
	for _, list := range []*[]string{&facts.Languages, &facts.Frameworks, &facts.Packages, &facts.APIs} {
		if *list == nil {
			*list = []string{}
		}
		slices.Sort(*list)
	}
}
