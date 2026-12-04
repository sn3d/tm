// Package client is the core of TM. It holds the domain types, the Backend
// interface and its repositories, Config, and the Client facade that the CLI
// and agents use.
//
// This package describes what TM does, not how it stores data. It must not
// import other internal packages, because they all import it.
package client
