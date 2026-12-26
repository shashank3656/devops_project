/** Ready build files. Each one only tests: it has no keys and releases nothing. */
export interface BuildTemplate { id: string; label: string; file: string; text: string }

const STACKS = [
  { id: 'node', label: 'Node.js', image: 'node:22', setup: ['- uses: actions/setup-node@v4', '  with:', '    node-version: 22', '    cache: npm'], steps: ['npm ci', 'npm run lint --if-present', 'npm test --if-present', 'npm run build --if-present'] },
  { id: 'go', label: 'Go', image: 'golang:1.25', setup: ['- uses: actions/setup-go@v5', '  with:', '    go-version-file: go.mod'], steps: ['go vet ./...', 'go test ./...', 'go build ./...'] },
  { id: 'python', label: 'Python', image: 'python:3.13', setup: ['- uses: actions/setup-python@v5', '  with:', "    python-version: '3.13'"], steps: ['pip install -r requirements.txt pytest', 'pytest'] },
];

const indent = (lines: string[], spaces: number) => lines.map((line) => ' '.repeat(spaces) + line).join('\n');

export function buildTemplates(provider: string): BuildTemplate[] {
  return STACKS.map((stack) => provider === 'gitlab'
    ? { id: stack.id, label: stack.label, file: '.gitlab-ci.yml', text: `stages: [test]\n\ntest:\n  stage: test\n  image: ${stack.image}\n  timeout: 20 minutes\n  rules:\n    - if: $CI_PIPELINE_SOURCE == "merge_request_event"\n    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH\n  script:\n${indent(stack.steps.map((step) => `- ${step}`), 4)}\n` }
    : { id: stack.id, label: stack.label, file: '.github/workflows/tests.yml', text: `name: Tests\n\non:\n  pull_request:\n  push:\n    branches: [main]\n  workflow_dispatch:\n\npermissions:\n  contents: read\n\nconcurrency:\n  group: tests-\${{ github.ref }}\n  cancel-in-progress: true\n\njobs:\n  test:\n    runs-on: ubuntu-latest\n    timeout-minutes: 20\n    steps:\n      - uses: actions/checkout@v4\n${indent(stack.setup, 6)}\n${indent(stack.steps.map((step) => `- run: ${step}`), 6)}\n` });
}
