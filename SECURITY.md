# Security policy

## Reporting a vulnerability

Please report security problems **privately** through GitHub:

1. Go to the repository's **Security** tab.
2. Choose **Report a vulnerability**.
3. Describe the problem, how to reproduce it, and what you think the impact is.

Direct link: <https://github.com/swiftugandan/emgp-gateway/security/advisories/new>

Please do not open a public issue, pull request or discussion for a suspected vulnerability.

## What to expect

This is a small project, so there are no service-level guarantees. We will try to acknowledge a report within a few days, keep you updated, and credit you in the advisory if you want that. We follow coordinated disclosure with a 90-day window. If a fix is ready sooner, we publish sooner.

## Supported versions

There are no releases yet, so only the `main` branch is supported. This table will be filled in once a release exists.

## Scope

A gateway handles credentials, so these areas matter most:

- token validation, scope and audience checks, and the rule that an inbound bearer token is never forwarded upstream
- task, cursor and resource isolation between principals
- request and header validation that decides whether a request reaches the upstream
- leaks of tokens, secrets or request content into logs, audit output or errors

Problems in the vendored conformance suite (`third_party/emgp-conformance/`) are in scope if they affect this project. Please also tell the suite's own authors where you can.
