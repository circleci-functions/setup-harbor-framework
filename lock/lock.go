// Package lock holds the hashed requirements setup-harbor-framework installs
// Harbor from: one per Harbor version and set of extras, so every package in
// the environment, not only Harbor, is checked against a hash compiled into
// the binary.
package lock

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DefaultVersion is installed when no version is asked for: the newest Harbor
// in locks/. A test keeps the two in step.
const DefaultVersion = "0.28.0"

//go:embed locks/*.txt
var files embed.FS

// Lock is a hashed requirements file for one Harbor version and set of extras.
type Lock struct {
	// Version is the Harbor version it pins.
	Version string
	// Extras are the Harbor extras it includes, sorted.
	Extras []string
	// Data is the requirements file.
	Data []byte
	// Custom is set for a file the user supplied rather than one shipped.
	Custom bool
}

// Name identifies the lock, such as 0.26.0 or 0.26.0+e2b, and is its file
// name in locks/ without .txt.
func (l Lock) Name() string {
	return Name(l.Version, l.Extras)
}

// Hash is the SHA-256 of Data, which tells two environments apart in a cache
// key even when they share a name.
func (l Lock) Hash() string {
	sum := sha256.Sum256(l.Data)
	return hex.EncodeToString(sum[:])
}

// Name joins a version and sorted extras the way locks/ names its files.
func Name(version string, extras []string) string {
	return strings.Join(append([]string{version}, extras...), "+")
}

var exactVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

var extraName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ParseExtras splits a comma-separated list of extras, as a config writes it,
// into sorted, de-duplicated, lower-case names.
func ParseExtras(s string) ([]string, error) {
	var out []string
	for e := range strings.SplitSeq(s, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !extraName.MatchString(e) {
			return nil, fmt.Errorf("%q is not a Harbor extra name", e)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.Sort(out)
	return out, nil
}

// Find returns the shipped lock for version and extras. An empty version means
// DefaultVersion. Versions are exact: what gets installed is decided when the
// config is written, not by whatever is newest when the job runs.
func Find(version string, extras []string) (Lock, error) {
	version = cmp.Or(strings.TrimPrefix(strings.TrimSpace(version), "v"), DefaultVersion)
	if !exactVersion.MatchString(version) {
		return Lock{}, fmt.Errorf("version must be an exact Harbor version such as %q, not %q", DefaultVersion, version)
	}
	name := Name(version, extras)
	data, err := files.ReadFile("locks/" + name + ".txt")
	if err != nil {
		return Lock{}, fmt.Errorf("setup-harbor-framework has no lock for Harbor %s; it has %s. Pass requirements-file to install another version or set of extras",
			describe(version, extras), strings.Join(Available(), ", "))
	}
	return Lock{Version: version, Extras: extras, Data: data}, nil
}

func describe(version string, extras []string) string {
	if len(extras) == 0 {
		return version
	}
	return version + " with extras " + strings.Join(extras, ",")
}

// Available returns the names of the shipped locks, oldest version first.
func Available() []string {
	entries, err := fs.ReadDir(files, "locks")
	if err != nil {
		panic("locks: " + err.Error())
	}
	var names []string
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), path.Ext(e.Name())))
	}
	slices.SortFunc(names, compareNames)
	return names
}

// compareNames orders lock names by version, then by extras.
func compareNames(a, b string) int {
	av, ax, _ := strings.Cut(a, "+")
	bv, bx, _ := strings.Cut(b, "+")
	return cmp.Or(CompareVersions(av, bv), strings.Compare(ax, bx))
}

// CompareVersions compares two exact versions numerically.
func CompareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if c := cmp.Compare(x, y); c != 0 {
			return c
		}
	}
	return 0
}

// harborPin finds Harbor's own line in a requirements file. A compiled file
// writes it plain, harbor==<version>, even when Harbor's extras were asked
// for: they become pins of their own.
var harborPin = regexp.MustCompile(`(?m)^harbor(?:\[[^\]]*\])?==([0-9][0-9A-Za-z.+-]*)`)

// FromFile turns a user's requirements file into a Lock. It must pin Harbor to
// an exact version, and version, when given, must match it. Extras can't be
// given alongside it: a compiled file doesn't record which extras went in, so
// they are compiled into the file instead. Hashes are not checked here: the
// install runs with --require-hashes, so a file without them fails there.
func FromFile(data []byte, version string, extras []string) (Lock, error) {
	if len(extras) > 0 {
		return Lock{}, fmt.Errorf("extras has no effect with requirements-file: compile them into the file instead, from harbor[%s]==<version>", strings.Join(extras, ","))
	}
	m := harborPin.FindSubmatch(data)
	if m == nil {
		return Lock{}, fmt.Errorf("requirements-file has no harbor==<version> line")
	}
	pinned := string(m[1])
	if v := strings.TrimPrefix(strings.TrimSpace(version), "v"); v != "" && v != pinned {
		return Lock{}, fmt.Errorf("version is %s, but requirements-file pins harbor==%s", v, pinned)
	}
	return Lock{Version: pinned, Data: data, Custom: true}, nil
}
