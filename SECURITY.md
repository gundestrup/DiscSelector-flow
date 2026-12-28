# Security policy

## Supported versions

Only the latest release gets security updates.

## Reporting a vulnerability

Please do not use public issues, discussions or pull requests for this. Report it
through [GitHub Security Advisories](https://github.com/gundestrup/DiscSelector-flow/security/advisories/new).

Say what can go wrong, how to repeat it, and which version and operating system
you use. Leave out your own disc list and your keys for TMDB and Discogs.

You can expect a first answer within a few days. A fix is released before the
advisory is published.

## What the program protects

It has no login. It listens on `127.0.0.1`, so only this computer can reach it,
and it refuses requests that a web site makes through your browser. *Safety* in
[CONTRIBUTING.md](CONTRIBUTING.md) lists the details. With `-addr` you can let
others on the network in; they can then see and change the open catalog. That is
how it is meant, and not a vulnerability.
