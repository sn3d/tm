// Package scope finds the project and the database instance that a command
// works on. It reads them from flags, environment variables, and the folder
// mappings in ~/.tm/config.yaml.
package scope

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sn3d/tm/internal/client"
)

// Override holds a project and instance from flags or environment variables.
// They win over folder mappings. An empty field means "not set".
type Override struct {
	Project  string
	Instance string
}

// Environment variable names checked when no flag is set.
const (
	EnvProject  = "TM_PROJECT"
	EnvInstance = "TM_INSTANCE"
)

// OverrideFromEnv fills only the empty fields of o from TM_PROJECT and
// TM_INSTANCE, so a flag always wins over the environment.
func OverrideFromEnv(o Override) Override {
	if o.Project == "" {
		o.Project = os.Getenv(EnvProject)
	}
	if o.Instance == "" {
		o.Instance = os.Getenv(EnvInstance)
	}
	return o
}

// Resolve returns the instance, project, and database path for a command.
// The override wins. Then the deepest mapped folder that contains cwd wins:
// with /repo -> A and /repo/sub -> B, the cwd /repo/sub/x gives B.
// If no override and no mapping match, it returns *UnmappedError.
func Resolve(cwd string, cfg *client.Config, override Override) (client.Resolved, error) {
	if cfg == nil {
		return client.Resolved{}, fmt.Errorf("resolve scope: no configuration loaded")
	}

	instance := override.Instance
	project := override.Project
	root := ""

	// The mapping also gives the instance when only the project is overridden.
	if project == "" {
		mappedInstance, mappedProject, mappedRoot, found, err := lookupMapping(cwd, cfg)
		if err != nil {
			return client.Resolved{}, err
		}
		if !found {
			return client.Resolved{}, &UnmappedError{Dir: cwd}
		}
		project, root = mappedProject, mappedRoot
		if instance == "" {
			instance = mappedInstance
		}
	}

	canonProject, err := client.CanonicalTicker(project)
	if err != nil {
		return client.Resolved{}, fmt.Errorf("resolve scope: %w", err)
	}

	if instance == "" {
		instance = cfg.DefaultInstance
	}
	if instance == "" {
		return client.Resolved{}, fmt.Errorf("no instance selected for project %s: "+
			"set default_instance in ~/.tm/config.yaml or pass --instance", canonProject)
	}

	dbPath, err := cfg.InstancePath(instance)
	if err != nil {
		return client.Resolved{}, err
	}

	return client.Resolved{
		Instance: instance,
		Project:  canonProject,
		DBPath:   dbPath,
		Root:     root,
	}, nil
}

// ResolveInstanceOnly is Resolve for commands that do not need a project,
// such as `tm project list` and `tm migrate`. Project can be empty in the result.
func ResolveInstanceOnly(cwd string, cfg *client.Config, override Override) (client.Resolved, error) {
	if cfg == nil {
		return client.Resolved{}, fmt.Errorf("resolve scope: no configuration loaded")
	}
	instance := override.Instance
	project := override.Project
	root := ""

	if instance == "" {
		// Ignore a lookup error, because these commands only need a connection.
		mappedInstance, mappedProject, mappedRoot, found, lookupErr := lookupMapping(cwd, cfg)
		if lookupErr == nil && found {
			instance = mappedInstance
			root = mappedRoot
			if project == "" {
				project = mappedProject
			}
		}
	}
	if instance == "" {
		instance = cfg.DefaultInstance
	}
	if instance == "" {
		return client.Resolved{}, fmt.Errorf("no instance configured; run 'tm init' to create one")
	}
	dbPath, err := cfg.InstancePath(instance)
	if err != nil {
		return client.Resolved{}, err
	}
	canonProject := ""
	if project != "" {
		if canonProject, err = client.CanonicalTicker(project); err != nil {
			return client.Resolved{}, fmt.Errorf("resolve scope: %w", err)
		}
	}
	return client.Resolved{Instance: instance, Project: canonProject, DBPath: dbPath, Root: root}, nil
}

// UnmappedError means the directory has no mapped project and no override
// was given. `tm init` uses it to detect a folder that is not set up yet.
type UnmappedError struct {
	Dir string
}

func (e *UnmappedError) Error() string {
	return fmt.Sprintf("no TM project mapped for %s\n\n"+
		"Run 'tm init' here or in a parent directory, or pass --project TICKER.", e.Dir)
}

// lookupMapping finds the deepest mapped folder that contains cwd.
// Paths are compared after symlink resolution, so a symlink and its target
// give the same project. The compare is case-sensitive, because some volumes are.
func lookupMapping(cwd string, cfg *client.Config) (instance, project, root string, found bool, err error) {
	if len(cfg.Mappings) == 0 {
		return "", "", "", false, nil
	}
	resolvedCwd, err := client.ExpandPath(cwd)
	if err != nil {
		return "", "", "", false, err
	}

	bestLen := -1
	var bestValue, bestRoot string
	for folder, value := range cfg.Mappings {
		key, err := client.ExpandPath(folder)
		if err != nil {
			// One bad mapping must not break the other lookups.
			continue
		}
		if !isPrefixDir(key, resolvedCwd) {
			continue
		}
		if len(key) > bestLen {
			bestLen, bestValue, bestRoot = len(key), value, key
		}
	}
	if bestLen < 0 {
		return "", "", "", false, nil
	}

	instance, project, err = client.ParseMapping(bestValue, cfg.DefaultInstance)
	if err != nil {
		return "", "", "", false, fmt.Errorf("mapping for %s: %w", bestRoot, err)
	}
	return instance, project, bestRoot, true, nil
}

// isPrefixDir reports whether dir is target or contains it.
// It compares whole segments, so /repo does not match /repository.
func isPrefixDir(dir, target string) bool {
	if dir == target {
		return true
	}
	withSep := dir
	if !strings.HasSuffix(withSep, string(filepath.Separator)) {
		withSep += string(filepath.Separator)
	}
	return strings.HasPrefix(target, withSep)
}

// LegacyProjectsDir returns ~/.tm/projects, the old storage root that
// `tm migrate` reads.
func LegacyProjectsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".tm", "projects"), nil
}

// SanitizePath turns a path into one directory name by replacing each
// separator with "-". Old databases are stored under these names.
func SanitizePath(p string) string {
	return strings.ReplaceAll(p, string(filepath.Separator), "-")
}

// UnsanitizePath reverses SanitizePath. The result is only a guess, because
// a "-" in a folder name looks like a separator. The caller must check
// that the directory exists.
func UnsanitizePath(name string) string {
	if name == "" {
		return ""
	}
	return strings.ReplaceAll(name, "-", string(filepath.Separator))
}

// LegacyDirsFor returns the old storage directories under root for cwd and
// each parent of cwd, nearest first. It returns only directories that exist,
// so a non-empty result means the folder has old data.
func LegacyDirsFor(cwd, root string) ([]string, error) {
	resolved, err := client.ExpandPath(cwd)
	if err != nil {
		return nil, err
	}
	var out []string
	for dir := resolved; ; {
		candidate := filepath.Join(root, SanitizePath(dir))
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			out = append(out, candidate)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return out, nil
}
