package javaproject

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ClasspathFile is the file a Java dependency task leaves beside its
// record: the compile classpath it resolved and prepared.
const (
	ClasspathFile          = "classpath.json"
	ClasspathSchemaVersion = "1"
	maxClasspathEntries    = 4096
)

// PreparedClasspath is the content of ClasspathFile.
type PreparedClasspath struct {
	SchemaVersion string `json:"schema_version"`
	// Module is the snapshot-relative module directory.
	Module string `json:"module"`
	// Artifacts are the JARs in classpath order.
	Artifacts []PreparedArtifact `json:"artifacts"`
	// Siblings are module directories of the same snapshot whose
	// production sources belong on the classpath.
	Siblings []string `json:"siblings"`
	// Unresolved names classpath dependencies without a prepared JAR.
	Unresolved []string `json:"unresolved"`
}

// PreparedArtifact is one verified JAR of the shared repository cache.
type PreparedArtifact struct {
	Name string `json:"name"`
	// Path is relative to the cache directory the record names.
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size_bytes"`
}

var (
	repositoryPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*(/[A-Za-z0-9][A-Za-z0-9_.-]*){3,}\.jar$`)
	sha256Hex      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// RepositoryPath is the path of a coordinate's file in a Maven repository
// layout, or "" when the coordinate cannot name one.
func RepositoryPath(c Coordinate, file string) string {
	if _, ok := ParseCoordinate(c.String()); !ok || strings.Contains(c.Group+"/"+file, "..") || strings.HasSuffix(c.Group, ".") ||
		strings.ContainsAny(file, "/\\") || !strings.HasPrefix(file, c.Artifact+"-"+c.Version) {
		return ""
	}
	return strings.ReplaceAll(c.Group, ".", "/") + "/" + c.Artifact + "/" + c.Version + "/" + file
}

// ParsePreparedClasspath reads and checks a ClasspathFile for the module.
func ParsePreparedClasspath(body []byte, module string) (PreparedClasspath, bool) {
	var doc PreparedClasspath
	if json.Unmarshal(body, &doc) != nil || doc.SchemaVersion != ClasspathSchemaVersion || doc.Module != module ||
		len(doc.Artifacts) > maxClasspathEntries || len(doc.Siblings) > maxClasspathEntries || len(doc.Unresolved) > maxClasspathEntries {
		return PreparedClasspath{}, false
	}
	for _, a := range doc.Artifacts {
		if a.Name == "" || len(a.Name) > 512 || !repositoryPath.MatchString(a.Path) || strings.Contains(a.Path, "..") || !sha256Hex.MatchString(a.SHA256) || a.Size <= 0 {
			return PreparedClasspath{}, false
		}
	}
	for _, s := range doc.Siblings {
		if s == "" || s == module || strings.HasPrefix(s, "/") || strings.Contains(s, "\\") {
			return PreparedClasspath{}, false
		}
		for _, seg := range strings.Split(s, "/") {
			if seg == "" || seg == ".." || (seg == "." && s != ".") {
				return PreparedClasspath{}, false
			}
		}
	}
	return doc, true
}
