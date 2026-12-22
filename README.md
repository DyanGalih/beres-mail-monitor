# Beres Mail Monitor

**Beres Mail Monitor** is an open-source, self-hosted email monitoring and deliverability intelligence application written in Go.

## Overview

Beres Mail Monitor provides centralized, provider-independent email monitoring, inbox placement testing, email authentication analysis, campaign deliverability testing, and historical diagnostic reporting.

- **Primary Interface:** Model Context Protocol (MCP)
- **Additional Interfaces:** REST API and CLI
- **License:** MIT (see [LICENSE](./LICENSE))

## Project Status

This repository is currently in the **initialization and discovery phase**. Application architecture, dependencies, and feature implementations will be added following product discovery and specification approval.

## Principles

- Read-only, non-invasive mailbox monitoring (never marks messages as read, triggers remote tracking pixels/links, or modifies/sends mail).
- Provider-independent core supporting multiple mailbox accounts across Gmail, Outlook, Hotmail, Yahoo Mail, AOL Mail, and future providers.
- Standalone open-source operation with no dependency on paid AI services or commercial credits.
- Email content is treated as untrusted data; mailbox credentials are never exposed through MCP.

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for contribution guidelines.
