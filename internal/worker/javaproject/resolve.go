package javaproject

import (
	"errors"
	"os"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// Repository returns the POM of an exact coordinate from a Maven
// repository. ErrNotInRepository means the repository does not hold it;
// any other error stops the resolution.
type Repository func(c Coordinate) ([]byte, error)

const (
	maxGraphNodes = 4096
	maxPOMLoads   = 4096
)

var (
	// ErrGraphTooLarge: the dependency graph or the POMs it needs exceed the
	// resolver's bounds.
	ErrGraphTooLarge = errors.New("Java dependency graph too large")
	// ErrNoPOM: the module has no readable pom.xml in the snapshot.
	ErrNoPOM = errors.New("module has no readable POM")
)

// ClasspathArtifact is one JAR of a resolved compile classpath.
type ClasspathArtifact struct {
	Coordinate
	Classifier string
}

// FileName is the artifact's file name in a Maven repository.
func (a ClasspathArtifact) FileName() string {
	name := a.Artifact + "-" + a.Version
	if a.Classifier != "" {
		name += "-" + a.Classifier
	}
	return name + ".jar"
}

// Name is groupId:artifactId:version[:classifier].
func (a ClasspathArtifact) Name() string {
	if a.Classifier != "" {
		return a.Coordinate.String() + ":" + a.Classifier
	}
	return a.Coordinate.String()
}

// Classpath is a Maven module's compile classpath (scopes compile and
// provided) as Maven 3 resolves it from the POMs alone.
type Classpath struct {
	// Artifacts are the repository JARs in Maven's classpath order.
	Artifacts []ClasspathArtifact
	// Siblings are the directories of the snapshot's own modules on the
	// classpath: their production sources stand in for the JAR.
	Siblings []string
	// Unresolved names the classpath dependencies without an artifact here:
	// version ranges, SNAPSHOT versions outside the snapshot, system scope,
	// values left as ${...}, types that are not a JAR.
	Unresolved []string
	// UnresolvedImports counts BOM imports of the module's POM chain that
	// could not be read (their managed versions are missing).
	UnresolvedImports int
	// Profiles: the module's POM chain declares dependencies in profiles,
	// which are not evaluated.
	Profiles bool
	// Declared is the number of dependency declarations the module's
	// effective POM holds, in any scope.
	Declared int
	// POMs is the number of repository POMs read.
	POMs int
}

// MavenModule reports whether the module's classpath is declared by a
// pom.xml in its own directory.
func MavenModule(m Module) bool {
	return (m.BuildSystem == "maven" || m.BuildSystem == "mixed") && slices.Contains(m.Manifests, path.Join(m.Dir, "pom.xml"))
}

// ResolveClasspath reads the module's POM, its parents and BOM imports and
// the POMs of its dependencies, and applies Maven's rules: inheritance,
// interpolation, dependency management, scopes, optional and excluded
// dependencies, and nearest-wins mediation. No POM content is executed;
// profiles, version ranges and repository declarations in POMs are not
// followed.
func ResolveClasspath(snapshotDir string, manifest source.Manifest, module Module, repo Repository) (Classpath, error) {
	if !MavenModule(module) {
		return Classpath{}, ErrNoPOM
	}
	root, err := os.OpenRoot(snapshotDir)
	if err != nil {
		return Classpath{}, err
	}
	defer root.Close()
	r := &classpathResolver{repo: repo, entries: map[string]source.Entry{}, raws: map[string]*rawPOM{}, models: map[string]*pomModel{},
		failed: map[string]error{}, building: map[string]bool{},
		read: func(e source.Entry) ([]byte, error) { return ReadManifest(root, e) }}
	for _, e := range manifest.Entries {
		if e.Kind == "file" && e.ExcludedReason == "" && e.Size != nil && *e.Size <= MaxManifestBytes && e.Encoding == "utf-8" &&
			path.Base(e.Path) == "pom.xml" && Included(e.Path) {
			r.entries[e.Path] = e
		}
	}
	rootPath := path.Join(module.Dir, "pom.xml")
	model, err := r.model(pomRef{path: rootPath}, 0)
	if err != nil {
		if r.readError != nil {
			return Classpath{}, r.readError
		}
		if soft(err) {
			return Classpath{}, ErrNoPOM
		}
		return Classpath{}, err
	}
	out, err := r.classpath(model, rootPath)
	if r.readError != nil {
		return Classpath{}, r.readError
	}
	out.POMs = r.loads
	return out, err
}

type classpathResolver struct {
	repo    Repository
	entries map[string]source.Entry
	read    func(source.Entry) ([]byte, error)
	// readError is a snapshot integrity failure: nothing is resolved from
	// a snapshot whose files changed.
	readError error
	raws      map[string]*rawPOM
	models    map[string]*pomModel
	failed    map[string]error
	building  map[string]bool
	artifacts map[string][]string
	loads     int
}

func soft(err error) bool {
	return errors.Is(err, ErrNotInRepository) || errors.Is(err, errInvalidPOM) || errors.Is(err, errParentChain)
}

// snapshotRaw is the parsed snapshot POM at p, or nil.
func (r *classpathResolver) snapshotRaw(p string) *rawPOM {
	if raw, done := r.raws[p]; done {
		return raw
	}
	r.raws[p] = nil
	e, ok := r.entries[p]
	if !ok {
		return nil
	}
	body, err := r.read(e)
	if err != nil {
		r.readError = err
		return nil
	}
	if raw, err := parsePOM(body); err == nil {
		r.raws[p] = raw
	}
	return r.raws[p]
}

// declaredParent is the snapshot POM a <parent> names through its relative
// path, when that POM declares the same coordinate (as written).
func (r *classpathResolver) declaredParent(pomPath string, raw *rawPOM) string {
	if raw.parent == nil {
		return ""
	}
	candidate := relativeParent(pomPath, raw.parent)
	if candidate == "" || candidate == pomPath {
		return ""
	}
	p := r.snapshotRaw(candidate)
	if p == nil || p.artifact != raw.parent.Name {
		return ""
	}
	group, version := p.group, p.version
	if p.parent != nil {
		if group == "" {
			group = p.parent.Group
		}
		if version == "" {
			version = p.parent.Version
		}
	}
	if group != raw.parent.Group || version != raw.parent.Version {
		return ""
	}
	return candidate
}

// snapshotIdentity is the coordinate a snapshot POM publishes, with
// properties of its snapshot parents applied.
func (r *classpathResolver) snapshotIdentity(pomPath string) (group, version string, ok bool) {
	raw := r.snapshotRaw(pomPath)
	if raw == nil {
		return "", "", false
	}
	group, version = raw.group, raw.version
	if raw.parent != nil {
		if group == "" {
			group = raw.parent.Group
		}
		if version == "" {
			version = raw.parent.Version
		}
	}
	if strings.Contains(group+version, "${") {
		props := &pomModel{rawProps: map[string]string{}}
		for p, hops := pomPath, 0; p != "" && hops < 16; hops++ {
			link := r.snapshotRaw(p)
			if link == nil {
				break
			}
			for k, v := range link.properties {
				if _, set := props.rawProps[k]; !set {
					props.rawProps[k] = v
				}
			}
			p = r.declaredParent(p, link)
		}
		group, version = props.interpolate(group, 0), props.interpolate(version, 0)
	}
	return group, version, group != "" && version != ""
}

// sibling is the snapshot POM that publishes the coordinate, or "".
func (r *classpathResolver) sibling(group, artifact, version string) string {
	if r.artifacts == nil {
		r.artifacts = map[string][]string{}
		paths := make([]string, 0, len(r.entries))
		for p := range r.entries {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			if raw := r.snapshotRaw(p); raw != nil {
				r.artifacts[raw.artifact] = append(r.artifacts[raw.artifact], p)
			}
		}
	}
	for _, p := range r.artifacts[artifact] {
		if g, v, ok := r.snapshotIdentity(p); ok && g == group && v == version {
			return p
		}
	}
	return ""
}

// pinnedVersion reads Maven's hard requirement "[1.2]" as 1.2. Every other
// range needs repository metadata and stays unresolved.
func pinnedVersion(v string) string {
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") && !strings.Contains(v, ",") {
		return strings.TrimSpace(v[1 : len(v)-1])
	}
	return v
}

func (r *classpathResolver) dependencyRef(group, artifact, version string) (pomRef, bool) {
	if p := r.sibling(group, artifact, version); p != "" {
		return pomRef{path: p}, true
	}
	c, ok := ParseCoordinate(group + ":" + artifact + ":" + pinnedVersion(version))
	return pomRef{coord: c}, ok
}

func (r *classpathResolver) model(ref pomRef, depth int) (*pomModel, error) {
	id := ref.id()
	if m, ok := r.models[id]; ok {
		return m, nil
	}
	if err, ok := r.failed[id]; ok {
		return nil, err
	}
	if depth > 24 || r.building[id] {
		return nil, errParentChain
	}
	r.building[id] = true
	m, err := r.build(ref, depth)
	delete(r.building, id)
	if err != nil {
		if soft(err) {
			r.failed[id] = err
		}
		return nil, err
	}
	r.models[id] = m
	return m, nil
}

func (r *classpathResolver) build(ref pomRef, depth int) (*pomModel, error) {
	var raw *rawPOM
	if ref.path != "" {
		if raw = r.snapshotRaw(ref.path); raw == nil {
			return nil, errInvalidPOM
		}
	} else {
		if r.loads++; r.loads > maxPOMLoads {
			return nil, ErrGraphTooLarge
		}
		body, err := r.repo(ref.coord)
		if err != nil {
			return nil, err
		}
		if len(body) > MaxRepositoryPOMBytes {
			return nil, errInvalidPOM
		}
		if raw, err = parsePOM(body); err != nil {
			return nil, err
		}
	}
	m := &pomModel{artifact: raw.artifact, packaging: raw.packaging, rawProps: map[string]string{}, profiles: raw.profileDependencies,
		rawDeps: raw.deps, rawManaged: raw.managed}
	group, version := raw.group, raw.version
	if raw.parent != nil {
		parent := pomRef{path: ""}
		if ref.path != "" {
			parent.path = r.declaredParent(ref.path, raw)
		}
		if parent.path == "" {
			c, ok := ParseCoordinate(raw.parent.Group + ":" + raw.parent.Name + ":" + raw.parent.Version)
			if !ok {
				return nil, errParentChain
			}
			parent.coord = c
		}
		pm, err := r.model(parent, depth+1)
		if err != nil {
			if soft(err) {
				return nil, errParentChain
			}
			return nil, err
		}
		m.parentGroup, m.parentArtifact, m.parentVersion = pm.group, pm.artifact, pm.version
		for k, v := range pm.rawProps {
			m.rawProps[k] = v
		}
		m.rawDeps, m.rawManaged = mergeDependencies(raw.deps, pm.rawDeps), mergeDependencies(raw.managed, pm.rawManaged)
		m.profiles = m.profiles || pm.profiles
		if group == "" {
			group = pm.group
		}
		if version == "" {
			version = pm.version
		}
	}
	for k, v := range raw.properties {
		m.rawProps[k] = v
	}
	// The model's own coordinate may use properties (${revision}); its own
	// fields are still empty here, so it cannot refer to itself.
	group, version = m.interpolate(group, 0), m.interpolate(version, 0)
	m.group, m.version = group, version
	if raw.relocation != nil {
		to := Coordinate{m.interpolate(raw.relocation.Group, 0), m.interpolate(raw.relocation.Artifact, 0), m.interpolate(raw.relocation.Version, 0)}
		if to.Group == "" {
			to.Group = m.group
		}
		if to.Artifact == "" {
			to.Artifact = m.artifact
		}
		if to.Version == "" {
			to.Version = m.version
		}
		m.relocation = &to
	}

	m.managedIndex = map[string]int{}
	var imports []pomDependency
	for _, d := range m.rawManaged {
		d = m.interpolateDependency(d)
		if d.Scope == "import" && d.Type == "pom" {
			imports = append(imports, d)
			continue
		}
		key := d.managementKey()
		if i, dup := m.managedIndex[key]; dup {
			m.managed[i] = d // a repeated declaration in one POM: the last one counts
			continue
		}
		m.managedIndex[key] = len(m.managed)
		m.managed = append(m.managed, d)
	}
	// Declared management wins over every import; the first import wins
	// over later ones.
	for _, d := range imports {
		bomRef, ok := r.dependencyRef(d.Group, d.Artifact, d.Version)
		if !ok {
			m.unresolvedImports++
			continue
		}
		bom, err := r.model(bomRef, depth+1)
		if err != nil {
			if !soft(err) {
				return nil, err
			}
			m.unresolvedImports++
			continue
		}
		m.unresolvedImports += bom.unresolvedImports
		for _, e := range bom.managed {
			key := e.managementKey()
			if _, set := m.managedIndex[key]; !set {
				m.managedIndex[key] = len(m.managed)
				m.managed = append(m.managed, e)
			}
		}
	}
	for _, d := range m.rawDeps {
		d = m.interpolateDependency(d)
		if i, ok := m.managedIndex[d.managementKey()]; ok {
			md := m.managed[i]
			if d.Version == "" {
				d.Version = md.Version
			}
			if d.Scope == "" {
				d.Scope = md.Scope
			}
			if d.Optional == "" {
				d.Optional = md.Optional
			}
			if len(d.Exclusions) == 0 {
				d.Exclusions = md.Exclusions
			}
		}
		m.deps = append(m.deps, d)
	}
	return m, nil
}

// artifactKind maps a dependency type to its file extension and implied
// classifier; known is false for types that are not a JAR on a classpath.
func artifactKind(kind string) (ext, classifier string, known bool) {
	switch kind {
	case "", "jar", "bundle", "ejb", "maven-plugin", "eclipse-plugin":
		return "jar", "", true
	case "test-jar":
		return "jar", "tests", true
	case "ejb-client":
		return "jar", "client", true
	case "pom":
		return "pom", "", true
	}
	return kind, "", false
}

type graphNode struct {
	dep                pomDependency
	ext, classifier    string
	known              bool
	depth, parent      int
	children           []int
	exclusions         []pomExclusion
	scope              string
	direct, unresolved bool
	sibling            string
}

type graphEdge struct {
	from, to int
	scope    string
}

func scopeRank(scope string) int {
	switch scope {
	case "compile":
		return 4
	case "runtime":
		return 3
	case "provided":
		return 2
	case "test":
		return 1
	}
	return 0
}

// derivedScope is the scope a dependency takes from the scope of the
// dependency that brought it in.
func derivedScope(parent, child string) string {
	switch {
	case child == "test":
		return child
	case parent == "compile":
		return child
	case parent == "test" || parent == "runtime":
		return parent
	}
	return "provided"
}

func dependencyName(d pomDependency) string {
	name := d.Group + ":" + d.Artifact + ":" + d.Version
	if len(name) > 256 {
		name = name[:256]
	}
	return name
}

func (r *classpathResolver) classpath(root *pomModel, rootPath string) (Classpath, error) {
	out := Classpath{Profiles: root.profiles, UnresolvedImports: root.unresolvedImports, Declared: len(root.deps)}
	var nodes []graphNode
	var edges []graphEdge
	var top []int
	index := map[string]int{}
	conflictKey := func(d pomDependency) (key, ext, classifier string, known bool) {
		ext, classifier, known = artifactKind(d.Type)
		if d.Classifier != "" {
			classifier = d.Classifier
		}
		return d.Group + ":" + d.Artifact + ":" + ext + ":" + classifier, ext, classifier, known
	}
	add := func(d pomDependency, parent, depth int, exclusions []pomExclusion) int {
		key, ext, classifier, known := conflictKey(d)
		index[key] = len(nodes)
		nodes = append(nodes, graphNode{dep: d, ext: ext, classifier: classifier, known: known, depth: depth, parent: parent, exclusions: exclusions})
		if parent >= 0 {
			nodes[parent].children = append(nodes[parent].children, len(nodes)-1)
		} else {
			top = append(top, len(nodes)-1)
		}
		return len(nodes) - 1
	}
	for _, d := range root.deps {
		scope := d.Scope
		if scope == "" {
			scope = "compile"
		}
		if d.Group == "" || d.Artifact == "" {
			continue
		}
		if scopeRank(scope) == 0 {
			// system scope names a file of the build machine; an unknown
			// scope is a value that was not interpolated.
			out.Unresolved = append(out.Unresolved, dependencyName(d))
			continue
		}
		key, _, _, _ := conflictKey(d)
		if _, dup := index[key]; dup {
			continue
		}
		i := add(d, -1, 1, d.Exclusions)
		nodes[i].direct, nodes[i].scope = true, scope
		edges = append(edges, graphEdge{-1, i, scope})
	}
	for i := 0; i < len(nodes); i++ {
		n := nodes[i]
		var m *pomModel
		var err error
		if p := r.sibling(n.dep.Group, n.dep.Artifact, n.dep.Version); p != "" && p != rootPath {
			nodes[i].sibling = p
			m, err = r.model(pomRef{path: p}, 0)
		} else {
			c, ok := ParseCoordinate(n.dep.Group + ":" + n.dep.Artifact + ":" + pinnedVersion(n.dep.Version))
			if !ok {
				nodes[i].unresolved = true
				continue
			}
			for hop := 0; ; hop++ {
				m, err = r.model(pomRef{coord: c}, 0)
				if err != nil || m.relocation == nil || hop == 4 {
					break
				}
				to, ok := ParseCoordinate(m.relocation.String())
				if !ok || to == c {
					break
				}
				c = to
			}
			nodes[i].dep.Group, nodes[i].dep.Artifact, nodes[i].dep.Version = c.Group, c.Artifact, c.Version
		}
		if err != nil {
			if !soft(err) {
				return out, err
			}
			// Maven goes on without the dependencies of a POM it cannot
			// read; the artifact itself may still exist.
			nodes[i].unresolved = nodes[i].sibling != ""
			continue
		}
		for _, c := range m.deps {
			scope := c.Scope
			if scope == "" {
				scope = "compile"
			}
			if scope != "compile" && scope != "runtime" || c.Optional == "true" || c.Group == "" || c.Artifact == "" {
				continue
			}
			if c.Group == root.group && c.Artifact == root.artifact {
				continue
			}
			if slices.ContainsFunc(n.exclusions, func(e pomExclusion) bool { return e.matches(c.Group, c.Artifact) }) {
				continue
			}
			exclusions := c.Exclusions
			// The module's own dependency management decides version and
			// scope of every transitive dependency and adds exclusions.
			if j, ok := root.managedIndex[c.managementKey()]; ok {
				md := root.managed[j]
				if md.Version != "" {
					c.Version = md.Version
				}
				if scopeRank(md.Scope) != 0 {
					scope = md.Scope
				}
				exclusions = append(slices.Clone(exclusions), md.Exclusions...)
			}
			key, _, _, _ := conflictKey(c)
			j, seen := index[key]
			if !seen {
				if len(nodes) >= maxGraphNodes {
					return out, ErrGraphTooLarge
				}
				j = add(c, i, n.depth+1, append(slices.Clone(n.exclusions), exclusions...))
			}
			edges = append(edges, graphEdge{i, j, scope})
		}
	}
	// A dependency reached on several paths takes the widest scope of them;
	// a direct declaration keeps its own.
	for changed := true; changed; {
		changed = false
		for _, e := range edges {
			if e.from < 0 || nodes[e.to].direct || nodes[e.from].scope == "" {
				continue
			}
			if s := derivedScope(nodes[e.from].scope, e.scope); scopeRank(s) > scopeRank(nodes[e.to].scope) {
				nodes[e.to].scope = s
				changed = true
			}
		}
	}
	siblings := map[string]bool{}
	var walk func(i int)
	walk = func(i int) {
		n := nodes[i]
		if n.scope == "compile" || n.scope == "provided" {
			a := ClasspathArtifact{Coordinate{n.dep.Group, n.dep.Artifact, n.dep.Version}, n.classifier}
			switch {
			case n.unresolved:
				out.Unresolved = append(out.Unresolved, dependencyName(n.dep))
			case n.ext == "pom":
			case !n.known || n.classifier != "" && !coordinatePart.MatchString(n.classifier):
				out.Unresolved = append(out.Unresolved, dependencyName(n.dep))
			case n.sibling != "":
				if dir := path.Dir(n.sibling); n.classifier != "" {
					out.Unresolved = append(out.Unresolved, dependencyName(n.dep))
				} else if !siblings[dir] {
					siblings[dir] = true
					out.Siblings = append(out.Siblings, dir)
				}
			default:
				out.Artifacts = append(out.Artifacts, a)
			}
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	for _, i := range top {
		walk(i)
	}
	return out, nil
}
