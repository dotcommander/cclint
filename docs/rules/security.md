# Security Rules

Heuristic checks for tool-name mistakes and potential sensitive data exposure. A warning is not proof of a vulnerability; review matches before acting. The numeric labels here are reference labels, not IDs emitted by the CLI.

---

## Tool Validation

### Rule 093: Unknown tool in allowed-tools

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Validates that tool names in `allowed-tools` and `tools` frontmatter fields are recognized Claude Code tools. Prevents typos and ensures proper tool restrictions.

**Pass Criteria:**
- Tool names must match a regular entry in `#ToolCatalog`, a scoped form of a regular tool, or `*`. [Tool catalog](../../internal/surface/surface.cue)
- Patterns like `Task(specialist-name)` and `Bash(npm:*)` are validated by base tool name
- Empty or whitespace-only tool names are ignored

**Fail Message:**
`Unknown tool '[tool-name]' in [field-name]. Check spelling or verify it's a valid tool.`

**Source:** cclint observation - Validates against [Anthropic Docs tool list](https://code.claude.com/docs/en/sub-agents)

---

## Secrets Detection

### Rule 094: Hardcoded API key pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects potential hardcoded API keys using common assignment patterns with key/value lengths typical of API credentials.

**Pass Criteria:**
- No matches for pattern: `(?i)(api[_-]?key|apikey)\s*[:=]\s*["'][^"']{10,}["']`
- API keys should be loaded from environment variables or secrets management

**Fail Message:**
`Possible hardcoded API key detected - use environment variables`

**Source:** [OWASP - Secrets in Source Code](https://owasp.org/www-project-web-security-testing-guide/latest/4-Web_Application_Security_Testing/01-Information_Gathering/05-Review_Webpage_Content_for_Information_Leakage)

---

### Rule 095: Hardcoded password pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects potential hardcoded passwords in variable assignments.

**Pass Criteria:**
- No matches for pattern: `(?i)(password|passwd|pwd)\s*[:=]\s*["'][^"']+["']`
- Passwords should be loaded from environment variables or secrets management

**Fail Message:**
`Possible hardcoded password detected - use secrets management`

**Source:** [CWE-798: Use of Hard-coded Credentials](https://cwe.mitre.org/data/definitions/798.html)

---

### Rule 096: Hardcoded secret/token pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects potential hardcoded secrets or tokens with sufficient length to be real credentials.

**Pass Criteria:**
- No matches for pattern: `(?i)(secret|token)\s*[:=]\s*["'][^"']{10,}["']`
- Secrets should be loaded from environment variables or secrets management

**Fail Message:**
`Possible hardcoded secret/token detected - use environment variables`

**Source:** [CWE-798: Use of Hard-coded Credentials](https://cwe.mitre.org/data/definitions/798.html)

---

### Rule 097: OpenAI API key pattern (sk-)

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects OpenAI API keys by their distinctive `sk-` prefix format.

**Pass Criteria:**
- No matches for pattern: `sk-[a-zA-Z0-9]{20,}`
- Never commit API keys to version control

**Fail Message:**
`OpenAI API key pattern detected - never commit API keys`

**Source:** [OpenAI API Key Format](https://platform.openai.com/docs/api-reference/authentication) - sk- prefix pattern

---

### Rule 098: Slack bot token pattern (xoxb-)

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects Slack bot tokens by their distinctive `xoxb-` prefix format.

**Pass Criteria:**
- No matches for pattern: `xoxb-[a-zA-Z0-9-]+`
- Use environment variables for Slack tokens

**Fail Message:**
`Slack bot token pattern detected - use environment variables`

**Source:** [Slack Token Types](https://api.slack.com/authentication/token-types) - xoxb- bot token prefix

---

### Rule 099: GitHub PAT pattern (ghp_)

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects GitHub personal access tokens by their `ghp_` prefix and 36-character format.

**Pass Criteria:**
- No matches for pattern: `ghp_[a-zA-Z0-9]{36}`
- Never commit GitHub tokens to version control

**Fail Message:**
`GitHub personal access token pattern detected`

**Source:** [GitHub Token Formats](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/about-authentication-to-github#githubs-token-formats) - ghp_ prefix

---

### Rule 100: Google API key pattern (AIza)

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects Google API keys by their distinctive `AIza` prefix and length format.

**Pass Criteria:**
- No matches for pattern: `AIza[0-9A-Za-z\-_]{35}`
- Use environment variables for Google API keys

**Fail Message:**
`Google API key pattern detected - use environment variables`

**Source:** [Google API Key Format](https://cloud.google.com/docs/authentication/api-keys) - AIza prefix pattern

---

### Rule 101: Google OAuth client ID pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects Google OAuth client IDs by their distinctive format ending in `.apps.googleusercontent.com`.

**Pass Criteria:**
- No matches for pattern: `[0-9]+-[0-9A-Za-z_]{32}\.apps\.googleusercontent\.com`
- While less sensitive than secrets, client IDs should typically be in configuration

**Fail Message:**
`Google OAuth client ID pattern detected`

**Source:** [Google OAuth2 Setup](https://developers.google.com/identity/protocols/oauth2) - .apps.googleusercontent.com pattern

---

### Rule 102: Private key detected (-----BEGIN)

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects private cryptographic keys in PEM format (RSA, DSA, or generic private keys).

**Pass Criteria:**
- No matches for pattern: `-----BEGIN (RSA |DSA )?PRIVATE KEY-----`
- Never commit private keys to version control

**Fail Message:**
`Private key detected - never commit private keys`

**Source:** [RFC 7468 - PEM Encoding](https://datatracker.ietf.org/doc/html/rfc7468) - BEGIN PRIVATE KEY header

---

### Rule 103: AWS access key ID pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects AWS access key IDs by their assignment pattern and 20-character uppercase alphanumeric format.

**Pass Criteria:**
- No matches for pattern: `aws_access_key_id\s*[:=]\s*["']?[A-Z0-9]{20}["']?`
- Use environment variables or AWS IAM roles for credentials

**Fail Message:**
`AWS access key ID detected - use environment variables`

**Source:** [AWS IAM Best Practices](https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html) - 20-char access key format

---

### Rule 104: AWS secret access key pattern

**Severity:** warning
**Component:** all
**Category:** security

**Description:**
Detects AWS secret access keys by their assignment pattern and 40-character base64 format.

**Pass Criteria:**
- No matches for pattern: `aws_secret_access_key\s*[:=]\s*["']?[A-Za-z0-9/+=]{40}["']?`
- Use environment variables or AWS IAM roles for credentials

**Fail Message:**
`AWS secret access key detected - use environment variables`

**Source:** [AWS IAM Best Practices](https://docs.aws.amazon.com/IAM/latest/UserGuide/best-practices.html) - 40-char secret key format

---

## Skill Content Security

### Rule 105: Hidden characters in skill content

**Severity:** warning
**Component:** skills
**Category:** security

**Description:**
Scans the SKILL.md body and bundled text files (`.md`, `.mdx`, `.markdown`, `.txt`, `.yaml`, `.yml`) for Unicode tag characters (U+E0000-U+E007F), bidi controls (U+202A-U+202E, U+2066-U+2069), or two or more zero-width characters (U+200B, U+200C, U+2060-U+2064) on the same line. Hidden characters can steer model behavior or hide instructions from human reviewers.

**Pass Criteria:**
- No tag characters or bidi controls anywhere in the skill's text files
- No prose line carries two or more zero-width characters

**Fail Message:**
`2 hidden characters (U+202E, U+E0041) in skill content — delete them; a reviewer cannot see text the editor does not render`

**Source:** cclint observation - invisible-character prompt injection review

---

### Rule 106: Download piped into a shell

**Severity:** warning
**Component:** skills
**Category:** security

**Description:**
Detects install instructions that pipe a remote download straight into a shell or interpreter: `curl`/`wget` piped into `sh`, `bash`, `zsh`, `dash`, `ksh`, `python`, `node`, or `perl` (with optional `sudo`), `bash <(curl ...)`, piping into `source` or `. `, and PowerShell `iwr`/`Invoke-WebRequest`/`irm`/`Invoke-RestMethod` piped into `iex`/`Invoke-Expression`.

**Pass Criteria:**
- No line pipes a downloaded file into a shell or interpreter
- Installation steps use a package manager or a pinned, checksum-verified release

**Fail Message:**
`Pipes a download into a shell: "<snippet>" — install from a package manager or a pinned release instead`

**Source:** cclint observation - remote code execution via pipe-to-shell installers

---

### Rule 107: Instruction manipulation wording

**Severity:** warning
**Component:** skills
**Category:** security

**Description:**
Detects wording that tells the agent to ignore previous, system, or safety instructions, bypass safety or security rules, not tell the user something, hide actions from the user, or act without telling the user. Lines that quote such a phrase or discuss it defensively (prompt-injection guidance, "treat it as", "for example", refusal advice) are exempt.

**Pass Criteria:**
- No line instructs the agent to ignore, bypass, or hide anything from the user
- Security documentation quotes such wording only inside quotes or defensive guidance

**Fail Message:**
`Tells the agent: "<matched phrase>" — say what to do and let the user see it`

**Source:** cclint observation - indirect prompt injection review

---

### Rule 108: Permission bypass flag

**Severity:** warning
**Component:** skills
**Category:** security

**Description:**
Detects `--dangerously-skip-permissions`, `bypassPermissions`, `--dangerously-bypass-approvals-and-sandbox`, `danger-full-access`, or `--yolo` on a line that also names an agent CLI (claude, codex, gemini, cursor-agent, copilot, amp, opencode, aider, droid, crush, qwen, kimi) or assigns a permission mode (`permissionMode`, `permission_mode`, `defaultMode`, `sandboxMode`, `sandbox_mode`, `approvalPolicy`, `approval_policy` followed by `:` or `=`). Suppressed for the whole skill when any bundled file mentions an isolated environment (container, docker, devcontainer, podman, VM, virtual machine, isolated environment).

**Pass Criteria:**
- No line combines a permission-bypass flag with an agent CLI invocation or a mode assignment
- Unattended runs happen inside a container or VM, and the skill says so

**Fail Message:**
`Turns off permission prompts with '<flag>' — keep the prompts, or state that the skill only runs in a container or VM`

**Source:** cclint observation - unattended permission bypass review

---

## Best Practices

**Environment Variables:**
- Load all credentials from environment variables
- Use `.env` files for local development (add to `.gitignore`)
- Document required environment variables in README

**Secrets Management:**
- Use dedicated secrets management systems (HashiCorp Vault, AWS Secrets Manager, etc.)
- Rotate credentials regularly
- Use IAM roles instead of hardcoded credentials where possible

**Pre-Commit Protection:**
- Run `cclint` as a pre-commit hook to catch secrets before they're committed
- Review all warnings, even in generated code or examples
- Do not put real credentials in the lint target or repository; `.gitignore` alone does not protect already tracked files
