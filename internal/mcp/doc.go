// Package mcp serves a TM client as MCP tools over stdio, so agents can
// work with tasks like the CLI does. Handlers only call client.Client.
// Keep domain logic in client, not here.
package mcp
