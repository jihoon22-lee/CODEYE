package javaproject

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// MaxRepositoryPOMBytes bounds one POM read from a Maven repository. The
// largest BOMs in public use are a few hundred KiB.
const MaxRepositoryPOMBytes = 4 << 20

var (
	// ErrNotInRepository: the repository answered that it does not hold the
	// file. Every other error of a Repository is a transport failure.
	ErrNotInRepository = errors.New("not in the Maven repository")
	errInvalidPOM      = errors.New("POM cannot be read")
	errParentChain     = errors.New("POM parent cannot be resolved")

	pomExpression = regexp.MustCompile(`\$\{([^${}]+)\}`)
)

type pomExclusion struct{ Group, Artifact string }

func (e pomExclusion) matches(group, artifact string) bool {
	return (e.Group == "*" || e.Group == group) && (e.Artifact == "*" || e.Artifact == artifact)
}

// pomDependency is one <dependency> of a POM, as written or interpolated.
type pomDependency struct {
	Group, Artifact, Version, Scope, Type, Classifier, Optional string
	Exclusions                                                  []pomExclusion
}

// managementKey is Maven's dependency management key
// (groupId:artifactId:type[:classifier]).
func (d pomDependency) managementKey() string {
	kind := d.Type
	if kind == "" {
		kind = "jar"
	}
	key := d.Group + ":" + d.Artifact + ":" + kind
	if d.Classifier != "" {
		key += ":" + d.Classifier
	}
	return key
}

type rawPOM struct {
	parent                              *mavenParent
	group, artifact, version, packaging string
	properties                          map[string]string
	deps, managed                       []pomDependency
	relocation                          *Coordinate
	// profileDependencies: a profile whose JDK, OS or file condition is not
	// evaluated declares dependencies or dependency management.
	profileDependencies bool
}

type xmlDependency struct {
	Group      string `xml:"groupId"`
	Artifact   string `xml:"artifactId"`
	Version    string `xml:"version"`
	Scope      string `xml:"scope"`
	Type       string `xml:"type"`
	Classifier string `xml:"classifier"`
	Optional   string `xml:"optional"`
	Exclusions []struct {
		Group    string `xml:"groupId"`
		Artifact string `xml:"artifactId"`
	} `xml:"exclusions>exclusion"`
}

func (d xmlDependency) dependency() pomDependency {
	out := pomDependency{Group: strings.TrimSpace(d.Group), Artifact: strings.TrimSpace(d.Artifact), Version: strings.TrimSpace(d.Version),
		Scope: strings.TrimSpace(d.Scope), Type: strings.TrimSpace(d.Type), Classifier: strings.TrimSpace(d.Classifier), Optional: strings.TrimSpace(d.Optional)}
	for _, e := range d.Exclusions {
		out.Exclusions = append(out.Exclusions, pomExclusion{strings.TrimSpace(e.Group), strings.TrimSpace(e.Artifact)})
	}
	return out
}

type xmlProperties struct {
	Values []struct {
		XMLName xml.Name
		Value   string `xml:",chardata"`
	} `xml:",any"`
}

// injectDependencies adds an active profile's declarations to its POM: a
// declaration of the same artifact replaces the POM's, others follow.
func injectDependencies(model, profile []pomDependency) []pomDependency {
	for _, d := range profile {
		if i := slices.IndexFunc(model, func(m pomDependency) bool { return m.managementKey() == d.managementKey() }); i >= 0 {
			model[i] = d
			continue
		}
		model = append(model, d)
	}
	return model
}

func xmlDependencies(in []xmlDependency) []pomDependency {
	out := make([]pomDependency, 0, len(in))
	for _, d := range in {
		out = append(out, d.dependency())
	}
	return out
}

// parsePOM reads the project-level declarations that decide a compile
// classpath. Build configuration is not read: nothing in a POM is ever
// executed.
func parsePOM(body []byte) (*rawPOM, error) {
	var doc struct {
		XMLName      xml.Name        `xml:"project"`
		Parent       *mavenParent    `xml:"parent"`
		Group        string          `xml:"groupId"`
		Artifact     string          `xml:"artifactId"`
		Version      string          `xml:"version"`
		Packaging    string          `xml:"packaging"`
		Properties   xmlProperties   `xml:"properties"`
		Dependencies []xmlDependency `xml:"dependencies>dependency"`
		Managed      []xmlDependency `xml:"dependencyManagement>dependencies>dependency"`
		Relocation   *struct {
			Group    string `xml:"groupId"`
			Artifact string `xml:"artifactId"`
			Version  string `xml:"version"`
		} `xml:"distributionManagement>relocation"`
		Profiles []struct {
			Activation *struct {
				Default  string    `xml:"activeByDefault"`
				JDK      string    `xml:"jdk"`
				OS       *struct{} `xml:"os"`
				File     *struct{} `xml:"file"`
				Property *struct {
					Name string `xml:"name"`
				} `xml:"property"`
			} `xml:"activation"`
			Properties   xmlProperties   `xml:"properties"`
			Dependencies []xmlDependency `xml:"dependencies>dependency"`
			Managed      []xmlDependency `xml:"dependencyManagement>dependencies>dependency"`
		} `xml:"profiles>profile"`
	}
	dec := xml.NewDecoder(bytes.NewReader(body))
	// Published POMs declare single-byte encodings and use HTML entities in
	// descriptions; neither changes the declarations read here.
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "utf-8", "utf8", "us-ascii", "ascii":
			return in, nil
		case "iso-8859-1", "iso8859-1", "latin1", "latin-1", "windows-1252", "cp1252", "iso-8859-15":
			return latin1Reader{in}, nil
		}
		return nil, fmt.Errorf("unsupported POM encoding")
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, errInvalidPOM
	}
	raw := &rawPOM{parent: doc.Parent, group: strings.TrimSpace(doc.Group), artifact: strings.TrimSpace(doc.Artifact),
		version: strings.TrimSpace(doc.Version), packaging: strings.TrimSpace(doc.Packaging), properties: map[string]string{},
		deps: xmlDependencies(doc.Dependencies), managed: xmlDependencies(doc.Managed)}
	if raw.parent != nil {
		raw.parent.Group, raw.parent.Name, raw.parent.Version = strings.TrimSpace(raw.parent.Group), strings.TrimSpace(raw.parent.Name), strings.TrimSpace(raw.parent.Version)
	}
	for _, p := range doc.Properties.Values {
		raw.properties[p.XMLName.Local] = strings.TrimSpace(p.Value)
	}
	if r := doc.Relocation; r != nil {
		raw.relocation = &Coordinate{strings.TrimSpace(r.Group), strings.TrimSpace(r.Artifact), strings.TrimSpace(r.Version)}
	}
	// A profile is injected into its own POM before inheritance. Without
	// user properties, a profile activated by a missing property
	// (<name>!x</name>) is on and one activated by a present property is
	// off. JDK, OS and file conditions are not evaluated and count as off,
	// so a profile that is active by default stays on beside them.
	var byDefault, active []int
	for i, p := range doc.Profiles {
		a := p.Activation
		switch {
		case a == nil:
		case a.Property != nil && strings.HasPrefix(strings.TrimSpace(a.Property.Name), "!") && a.JDK == "" && a.OS == nil && a.File == nil:
			active = append(active, i)
		case a.JDK != "" || a.OS != nil || a.File != nil:
			if len(p.Dependencies)+len(p.Managed) > 0 {
				raw.profileDependencies = true
			}
		case strings.TrimSpace(a.Default) == "true" && a.Property == nil:
			byDefault = append(byDefault, i)
		}
	}
	if len(active) == 0 {
		active = byDefault
	}
	for _, i := range active {
		p := doc.Profiles[i]
		for _, v := range p.Properties.Values {
			raw.properties[v.XMLName.Local] = strings.TrimSpace(v.Value)
		}
		raw.deps = injectDependencies(raw.deps, xmlDependencies(p.Dependencies))
		raw.managed = injectDependencies(raw.managed, xmlDependencies(p.Managed))
	}
	if raw.artifact == "" {
		return nil, errInvalidPOM
	}
	return raw, nil
}

// latin1Reader decodes ISO-8859-1 (each byte is its code point). The
// Windows-1252 differences are punctuation outside coordinates.
type latin1Reader struct{ in io.Reader }

func (r latin1Reader) Read(p []byte) (int, error) {
	if len(p) < 2 {
		return 0, io.ErrShortBuffer
	}
	buf := make([]byte, len(p)/2)
	n, err := r.in.Read(buf)
	out := 0
	for _, b := range buf[:n] {
		if b < 0x80 {
			p[out] = b
			out++
		} else {
			p[out], p[out+1] = 0xc0|b>>6, 0x80|b&0x3f
			out += 2
		}
	}
	return out, err
}

// pomRef names a POM: a verified snapshot file or a repository coordinate.
type pomRef struct {
	path  string
	coord Coordinate
}

func (r pomRef) id() string {
	if r.path != "" {
		return "snapshot:" + r.path
	}
	return "repository:" + r.coord.String()
}

// pomModel is Maven's effective model of one POM, as far as dependencies
// go: inheritance, then interpolation, then BOM imports, then management of
// the POM's own dependencies.
type pomModel struct {
	group, artifact, version, packaging        string
	parentGroup, parentArtifact, parentVersion string
	rawProps                                   map[string]string
	rawDeps, rawManaged                        []pomDependency
	deps, managed                              []pomDependency
	managedIndex                               map[string]int
	relocation                                 *Coordinate
	// profiles: the POM or one of its parents has profile dependencies.
	profiles bool
	// unresolvedImports counts BOM imports that could not be read.
	unresolvedImports int
}

func mergeDependencies(child, parent []pomDependency) []pomDependency {
	out := append([]pomDependency{}, child...)
	seen := map[string]bool{}
	for _, d := range child {
		seen[d.managementKey()] = true
	}
	for _, d := range parent {
		if !seen[d.managementKey()] {
			out = append(out, d)
		}
	}
	return out
}

func (m *pomModel) lookup(name string) (string, bool) {
	field := name
	for _, prefix := range []string{"project.", "pom."} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			field = rest
			switch field {
			case "groupId":
				return m.group, m.group != ""
			case "artifactId":
				return m.artifact, m.artifact != ""
			case "version":
				return m.version, m.version != ""
			case "packaging":
				if m.packaging == "" {
					return "jar", true
				}
				return m.packaging, true
			case "parent.groupId":
				return m.parentGroup, m.parentGroup != ""
			case "parent.artifactId":
				return m.parentArtifact, m.parentArtifact != ""
			case "parent.version":
				return m.parentVersion, m.parentVersion != ""
			}
			return "", false
		}
	}
	if v, ok := m.rawProps[name]; ok {
		return v, true
	}
	// Maven still accepts the unprefixed model fields of old POMs.
	switch name {
	case "groupId":
		return m.group, m.group != ""
	case "artifactId":
		return m.artifact, m.artifact != ""
	case "version":
		return m.version, m.version != ""
	}
	return "", false
}

// interpolate replaces ${...} with model fields and properties. An
// expression without a value (a JVM or environment property, build paths)
// stays as written, so the declaration that holds it stays unresolved.
func (m *pomModel) interpolate(value string, depth int) string {
	if depth > 16 || !strings.Contains(value, "${") {
		return value
	}
	return pomExpression.ReplaceAllStringFunc(value, func(expr string) string {
		name := expr[2 : len(expr)-1]
		v, ok := m.lookup(name)
		if !ok || v == expr {
			return expr
		}
		return m.interpolate(v, depth+1)
	})
}

func (m *pomModel) interpolateDependency(d pomDependency) pomDependency {
	out := pomDependency{Group: m.interpolate(d.Group, 0), Artifact: m.interpolate(d.Artifact, 0), Version: m.interpolate(d.Version, 0),
		Scope: m.interpolate(d.Scope, 0), Type: m.interpolate(d.Type, 0), Classifier: m.interpolate(d.Classifier, 0), Optional: m.interpolate(d.Optional, 0)}
	for _, e := range d.Exclusions {
		out.Exclusions = append(out.Exclusions, pomExclusion{m.interpolate(e.Group, 0), m.interpolate(e.Artifact, 0)})
	}
	return out
}

// relativeParent is the snapshot path a <parent> points at, or "".
func relativeParent(pomPath string, parent *mavenParent) string {
	rel := "../pom.xml"
	if parent.RelativePath != nil {
		rel = strings.TrimSpace(*parent.RelativePath)
	}
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return ""
	}
	candidate := path.Join(path.Dir(pomPath), rel)
	if path.Base(candidate) != "pom.xml" {
		candidate = path.Join(candidate, "pom.xml")
	}
	if candidate == ".." || strings.HasPrefix(candidate, "../") {
		return ""
	}
	return candidate
}
