// Package app wires a client.Config to a backend and returns a ready
// *client.Client. Entry points such as cmd and internal/mcp must build
// their client with NewClient, not build the backend themselves.
package app
