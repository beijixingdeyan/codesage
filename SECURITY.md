# Security Policy

## Supported Versions

| Version | Supported          |
| ------- | ------------------ |
| >= 0.1  | :white_check_mark: |

## Reporting a Vulnerability

codesage is a fully local tool: it does **not** phone home, collect
telemetry, or upload your code anywhere. Still, we treat security seriously.

Please report vulnerabilities privately — do **not** open a public issue
for a security problem. Send a report to the maintainers via
[GitHub Security Advisories](https://github.com/codesage/codesage/security/advisories/new).

We acknowledge reports within 5 business days and ship a fix as soon as a
reproducible case is confirmed.

## Attack surface notes

- The HTTP API (`codesage serve`) binds to localhost by default. If you expose
  it on a network, restrict access (firewall / reverse-proxy auth): it is an
  **unauthenticated** read/index API by design.
- Plugin loading (`codesage plugins --load`) executes native code from the
  given shared library. Only load plugins you trust, from a writable path you
  control.
- Snapshot/journal files are not encrypted. Indexed source is plain text in
  memory and on disk (`.codesage/`). Keep the index path inside your project.