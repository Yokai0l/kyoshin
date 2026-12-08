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

cobweb is a client-side CLI: it makes outbound HTTP requests and reads public
pages. It runs no server and stores no secrets. Relevant reports include, for
example, a way to make it crawl outside its configured scope, a parser bug that
crashes or hangs on hostile input, or a path that leaks data to an unintended
destination.

Out of scope: how you *use* the tool. cobweb is for authorized testing only;
misuse against systems you do not own or have permission to test is your
responsibility, not a vulnerability in the tool.

## Supported versions

This is pre-1.0 software; only the latest commit on the default branch is
supported.
