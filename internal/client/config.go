package client

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config merges the central registry (~/.tm/config.yaml) with the repo
// files (taskmanager.yaml, taskmanager.local.yaml). Only the central
// Mappings decide which project a folder belongs to.
type Config struct {
	// Backend names the backend. Only sqlite exists.
	Backend string            `yaml:"backend,omitempty"`
	Options map[string]string `yaml:"options,omitempty"`

	// Instances are the named databases. A project is in exactly one
	// instance.
	Instances map[string]Instance `yaml:"instances,omitempty"`

	// DefaultInstance is used when a mapping or flag gives no instance.
	DefaultInstance string `yaml:"default_instance,omitempty"`

	// Mappings maps a repo folder to "instance/TICKER", or to "TICKER" for
	// DefaultInstance. Keys are absolute paths with symlinks resolved.
	Mappings map[string]string `yaml:"mappings,omitempty"`

	// Actor is the actor of the Client's events. Empty means ActorSystem.
	Actor string `yaml:"actor,omitempty"`

	Styling Styling `yaml:"styling,omitempty"`

	// Resolved is not in YAML. The root command sets it. A zero value means
	// no project was found.
	Resolved Resolved `yaml:"-"`
}

// Instance is one named database. Only DriverSQLite exists.
type Instance struct {
	Driver string `yaml:"driver,omitempty"`
	Path   string `yaml:"path,omitempty"`
}

// Resolved tells which project and database a command uses. scope.Resolve
// makes it.
type Resolved struct {
	Instance string // e.g. "local"
	Project  string // canonical ticker, e.g. "tm"
	DBPath   string // expanded absolute path to the sqlite file
	Root     string // matched mapped folder; "" for flag or env overrides
}

// IsZero reports whether no project was found.
func (r Resolved) IsZero() bool { return r.Project == "" }

// DriverSQLite is the only instance driver.
const DriverSQLite = "sqlite"

// DefaultInstanceName is the instance `tm init` creates on first run.
const DefaultInstanceName = "local"

// CfgKey is the context key for a *Config:
// ctx.Value(client.CfgKey).(*client.Config).
var CfgKey = (*Config)(nil)

const (
	// CentralConfigSubpath is the central registry, relative to $HOME.
	CentralConfigSubpath = ".tm/config.yaml"
	// legacyGlobalConfigSubpath is read so old users keep their actor and
	// styling. TM never writes it.
	legacyGlobalConfigSubpath = ".tm/taskmanager.yaml"

	projectConfigFilename = "taskmanager.yaml"
	localConfigFilename   = "taskmanager.local.yaml"
)

// DefaultDBFilename is the sqlite file the default instance points at.
const DefaultDBFilename = "local.db"

// CentralConfigPath returns the absolute path of ~/.tm/config.yaml.
func CentralConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, CentralConfigSubpath), nil
}

// ExpandPath expands "~", makes the path absolute, and resolves symlinks, so
// a folder and a symlink to it are the same project. When the path does not
// exist, it returns the clean absolute path. An empty path gives "".
func ExpandPath(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", p, err)
		}
		p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", p, err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return filepath.Clean(abs), nil
}

// ExpandDirPath is ExpandPath for a file that may not exist yet, such as a
// new database. It still resolves symlinks in the parent folder.
func ExpandDirPath(p string) (string, error) {
	expanded, err := ExpandPath(p)
	if err != nil {
		return "", err
	}
	if _, statErr := os.Stat(expanded); statErr == nil {
		return expanded, nil
	}
	dir, base := filepath.Split(expanded)
	resolvedDir, err := ExpandPath(filepath.Clean(dir))
	if err != nil {
		return expanded, nil //nolint:nilerr // best effort
	}
	return filepath.Join(resolvedDir, base), nil
}

// ParseMapping splits a mapping value into instance and canonical ticker.
// It returns an error when there is no instance and defaultInstance is empty.
//
//	"local/TM" -> ("local", "tm")
//	"TM"       -> (defaultInstance, "tm")
func ParseMapping(value, defaultInstance string) (instance, ticker string, err error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", "", fmt.Errorf("mapping value is empty")
	}
	instance = defaultInstance
	tickerPart := trimmed
	if slash := strings.LastIndex(trimmed, "/"); slash >= 0 {
		instance, tickerPart = trimmed[:slash], trimmed[slash+1:]
		if instance == "" {
			return "", "", fmt.Errorf("mapping %q: missing instance before '/'", value)
		}
	}
	canon, err := CanonicalTicker(tickerPart)
	if err != nil {
		return "", "", fmt.Errorf("mapping %q: %w", value, err)
	}
	if instance == "" {
		return "", "", fmt.Errorf("mapping %q: no instance given and no default_instance configured", value)
	}
	return instance, canon, nil
}

// FormatMapping always writes the instance, so the mapping stays correct if
// default_instance changes.
func FormatMapping(instance, ticker string) string {
	return instance + "/" + ticker
}

// InstancePath returns the expanded database path of an instance. It
// returns an error for an unknown instance, a driver other than sqlite, or
// an empty path.
func (c *Config) InstancePath(name string) (string, error) {
	inst, ok := c.Instances[name]
	if !ok {
		return "", fmt.Errorf("unknown instance %q; configured instances: %s",
			name, strings.Join(c.InstanceNames(), ", "))
	}
	if inst.Driver != "" && inst.Driver != DriverSQLite {
		return "", fmt.Errorf("instance %q uses driver %q, but only %q is implemented",
			name, inst.Driver, DriverSQLite)
	}
	if inst.Path == "" {
		return "", fmt.Errorf("instance %q has no path configured", name)
	}
	return ExpandDirPath(inst.Path)
}

// InstanceNames returns the instance names, sorted.
func (c *Config) InstanceNames() []string {
	out := make([]string, 0, len(c.Instances))
	for name := range c.Instances {
		out = append(out, name)
	}
	sortStrings(out)
	return out
}

// sortStrings is an insertion sort, for a few instance names.
func sortStrings(in []string) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}

// ConfigFromYAML loads a Config from a YAML file at the given path.
func ConfigFromYAML(filename string) (*Config, error) {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", filename, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", filename, err)
	}
	return &cfg, nil
}

// DefaultConfig loads these files. Each file overrides the files before it:
//
//  1. ~/.tm/taskmanager.yaml: old global file (actor, styling).
//  2. ~/.tm/config.yaml: the central registry.
//  3. ./taskmanager.yaml: repo settings (actor, styling).
//  4. ./taskmanager.local.yaml: settings for this user or machine.
//
// All files are optional. It does not set Resolved; scope.Resolve does that.
func DefaultConfig() (*Config, error) {
	var legacy, central *Config
	if home, err := os.UserHomeDir(); err == nil {
		var loadErr error
		legacy, loadErr = loadOptional(filepath.Join(home, legacyGlobalConfigSubpath))
		if loadErr != nil {
			return nil, loadErr
		}
		central, loadErr = loadOptional(filepath.Join(home, CentralConfigSubpath))
		if loadErr != nil {
			return nil, loadErr
		}
	}

	project, err := loadOptional(projectConfigFilename)
	if err != nil {
		return nil, err
	}
	local, err := loadOptional(localConfigFilename)
	if err != nil {
		return nil, err
	}

	merged := mergeConfigs(mergeConfigs(mergeConfigs(legacy, central), project), local)
	return merged, nil
}

func loadOptional(path string) (*Config, error) {
	cfg, err := ConfigFromYAML(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return cfg, nil
}

// mergeConfigs puts over on top of base. A non-empty value in over wins.
// Maps and Styling merge for each key.
func mergeConfigs(base, over *Config) *Config {
	merged := &Config{}
	if base != nil {
		merged.Backend = base.Backend
		merged.Actor = base.Actor
		merged.DefaultInstance = base.DefaultInstance
		merged.Options = copyStringMap(base.Options)
		merged.Instances = copyInstanceMap(base.Instances)
		merged.Mappings = copyStringMap(base.Mappings)
		merged.Styling = base.Styling
	}
	if over != nil {
		if over.Backend != "" {
			merged.Backend = over.Backend
		}
		if over.Actor != "" {
			merged.Actor = over.Actor
		}
		if over.DefaultInstance != "" {
			merged.DefaultInstance = over.DefaultInstance
		}
		for k, v := range over.Options {
			if merged.Options == nil {
				merged.Options = map[string]string{}
			}
			merged.Options[k] = v
		}
		for k, v := range over.Instances {
			if merged.Instances == nil {
				merged.Instances = map[string]Instance{}
			}
			merged.Instances[k] = v
		}
		for k, v := range over.Mappings {
			if merged.Mappings == nil {
				merged.Mappings = map[string]string{}
			}
			merged.Mappings[k] = v
		}
		merged.Styling = mergeStyling(merged.Styling, over.Styling)
	}
	return merged
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func copyInstanceMap(in map[string]Instance) map[string]Instance {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]Instance, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// SaveCentral writes ~/.tm/config.yaml and creates its folder when needed.
// It does not write Options or Resolved.
func (c *Config) SaveCentral() error {
	path, err := CentralConfigPath()
	if err != nil {
		return err
	}
	out := Config{
		Backend:         c.Backend,
		Instances:       c.Instances,
		DefaultInstance: c.DefaultInstance,
		Mappings:        c.Mappings,
		Actor:           c.Actor,
		Styling:         c.Styling,
	}
	body, err := yaml.Marshal(out)
	if err != nil {
		return fmt.Errorf("marshal central config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// SetMapping maps folder to instance/TICKER. It expands the folder with
// ExpandPath.
func (c *Config) SetMapping(folder, instance, ticker string) error {
	key, err := ExpandPath(folder)
	if err != nil {
		return err
	}
	canon, err := CanonicalTicker(ticker)
	if err != nil {
		return err
	}
	if c.Mappings == nil {
		c.Mappings = map[string]string{}
	}
	c.Mappings[key] = FormatMapping(instance, canon)
	return nil
}
