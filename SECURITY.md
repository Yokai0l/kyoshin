# Security Policy

## Reporting a vulnerability

Please report security vulnerabilities **privately** — do not open a public
issue.

Preferred: open a private advisory on the GitHub repository via
**Security → Advisories → Report a vulnerability**. This keeps the report
confidential until a fix is available.

Please include:

- a description of the issue and its impact;
- steps to reproduce (a minimal case is ideal);
- the version or commit you tested.

You can expect an acknowledgement within a few days. Once the issue is confirmed
and fixed we will coordinate a disclosure timeline and credit you if you wish.

## Scope

kyoshin is a client-side CLI: it makes outbound HTTP requests and reads public
pages. It runs no server and stores no secrets. Relevant reports include, for
example, a way to make it crawl outside its configured scope, a parser bug that
crashes or hangs on hostile input, or a path that leaks data to an unintended
destination.

Out of scope: how you *use* the tool. kyoshin is for authorized testing only;
misuse against systems you do not own or have permission to test is your
responsibility, not a vulnerability in the tool.

Implemented safety rails (a way to bypass any of these is in scope): each
response body is read through a 10 MiB limit; only `text/html` /
`application/xhtml+xml` is parsed; the crawl stays within the configured host
scope, redirects included; credentials (`Authorization`, `Cookie`, custom `-H`
headers) are stripped when a redirect downgrades `https → http`; and, for a
public-hostname target, an SSRF guard refuses private, loopback, link-local and
cloud-metadata IPs (override with `-allow-private`; localhost/IP targets and
`-proxy` runs are exempt). TLS verification is on unless `-insecure` is set.

## Supported versions

This is pre-1.0 software; only the latest commit on the default branch is
supported.
