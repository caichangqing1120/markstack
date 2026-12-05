package workspace

import (
	"bytes"
	"hash/fnv"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// GraphNode represents a Markdown note or #tag hub in the workspace knowledge graph.
type GraphNode struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	RelSlash string  `json:"relSlash,omitempty"`
	AbsPath  string  `json:"absPath,omitempty"`
	Folder   string  `json:"folder,omitempty"`
	Kind     string  `json:"kind"` // "note" or "tag"
	Degree   int     `json:"degree"`
	Orphan   bool    `json:"orphan"`
	Active   bool    `json:"active"`
	X        float32 `json:"x"` // normalized [-1, 1]
	Y        float32 `json:"y"` // normalized [-1, 1]
}

// GraphEdge represents a directed/undirected connection between two nodes in VaultGraph.Nodes.
type GraphEdge struct {
	Source int    `json:"source"`
	Target int    `json:"target"`
	Kind   string `json:"kind"` // "link" or "tag"
}

// VaultGraph holds laid-out nodes and edges for local or global knowledge visualization.
type VaultGraph struct {
	Nodes       []GraphNode `json:"nodes"`
	Edges       []GraphEdge `json:"edges"`
	OrphanCount int         `json:"orphanCount"`
}

// BuildVaultGraph constructs and deterministically lays out the workspace knowledge graph.
// When maxHops > 0 and focusAbsPath is non-empty, only the maxHops neighborhood around focusAbsPath is returned.
func BuildVaultGraph(root, focusAbsPath string, maxHops int, includeTags bool) (VaultGraph, error) {
	var out VaultGraph
	if strings.TrimSpace(root) == "" {
		return out, os.ErrNotExist
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return out, err
	}
	if eval, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	focusClean := ""
	if strings.TrimSpace(focusAbsPath) != "" {
		if fc, fErr := filepath.Abs(focusAbsPath); fErr == nil {
			if evalF, eErr := filepath.EvalSymlinks(fc); eErr == nil {
				focusClean = evalF
			} else {
				focusClean = filepath.Clean(fc)
			}
		}
	}

	rootHandle, err := os.OpenRoot(absRoot)
	if err != nil {
		return out, err
	}
	defer rootHandle.Close()

	type rawDoc struct {
		rel      string
		relSlash string
		absPath  string
		title    string
		src      string
		tags     []string
	}
	var docs []rawDoc
	noteIdxByRel := make(map[string]int)

	_ = fs.WalkDir(rootHandle.FS(), ".", func(rel string, entry fs.DirEntry, walkErr error) error {
		if len(docs) >= 20000 {
			return fs.SkipAll
		}
		if walkErr != nil || rel == "." {
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			if strings.HasPrefix(name, ".") || excludedSearchDir(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !entry.Type().IsRegular() || !IsMarkdown(name) {
			return nil
		}
		info, statErr := rootHandle.Lstat(rel)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return nil
		}
		rawBytes, readErr := rootHandle.ReadFile(rel)
		if readErr != nil || bytes.IndexByte(rawBytes, 0) >= 0 {
			return nil
		}
		cleanBytes := bytes.TrimPrefix(rawBytes, utf8BOM)
		title, tagSet := extractNoteMetadata(name, cleanBytes)
		if strings.TrimSpace(title) == "" {
			title = strings.TrimSuffix(name, filepath.Ext(name))
		}
		var tags []string
		for tg := range tagSet {
			tags = append(tags, tg)
		}
		slices.Sort(tags)

		relSlash := filepath.ToSlash(rel)
		absPath := filepath.Join(absRoot, filepath.FromSlash(rel))
		idx := len(docs)
		docs = append(docs, rawDoc{
			rel:      rel,
			relSlash: relSlash,
			absPath:  absPath,
			title:    title,
			src:      string(cleanBytes),
			tags:     tags,
		})
		noteIdxByRel[relSlash] = idx
		noteIdxByRel[strings.ToLower(relSlash)] = idx
		return nil
	})

	if len(docs) == 0 {
		return out, nil
	}

	nodes := make([]GraphNode, 0, len(docs)+16)
	focusIdx := -1
	for i, d := range docs {
		folder := filepath.ToSlash(filepath.Dir(d.rel))
		if folder == "." {
			folder = ""
		}
		active := focusClean != "" && d.absPath == focusClean
		if active {
			focusIdx = i
		}
		nodes = append(nodes, GraphNode{
			ID:       "note:" + d.relSlash,
			Label:    d.title,
			RelSlash: d.relSlash,
			AbsPath:  d.absPath,
			Folder:   folder,
			Kind:     "note",
			Active:   active,
		})
	}

	type edgeKey struct{ a, b int }
	seenEdges := make(map[edgeKey]bool)
	var edges []GraphEdge
	addEdge := func(u, v int, kind string) {
		if u == v || u < 0 || v < 0 {
			return
		}
		lo, hi := min(u, v), max(u, v)
		if seenEdges[edgeKey{lo, hi}] {
			return
		}
		seenEdges[edgeKey{lo, hi}] = true
		edges = append(edges, GraphEdge{Source: u, Target: v, Kind: kind})
	}

	fileSet := make(map[string]bool, len(docs)*2)
	for _, d := range docs {
		fileSet[d.relSlash] = true
		fileSet[strings.ToLower(d.relSlash)] = true
	}

	tagIdx := make(map[string]int)
	for srcIdx, d := range docs {
		for _, wl := range ParseWikiLinks([]byte(d.src)) {
			if wl.Target == "" {
				continue
			}
			if resolved, ok := ResolveWikiLinkTarget(absRoot, d.relSlash, wl.Target); ok {
				if dstIdx, exists := noteIdxByRel[strings.ToLower(resolved)]; exists {
					addEdge(srcIdx, dstIdx, "link")
				}
			}
		}
		for _, rl := range scanRelativeMarkdownLinks(d.src) {
			if resolved, ok := resolveRelativeTarget(d.relSlash, rl.target, fileSet); ok {
				if dstIdx, exists := noteIdxByRel[strings.ToLower(resolved)]; exists {
					addEdge(srcIdx, dstIdx, "link")
				}
			}
		}
		if includeTags {
			for _, tg := range d.tags {
				normTag := strings.ToLower(strings.TrimSpace(tg))
				if normTag == "" {
					continue
				}
				tIdx, exists := tagIdx[normTag]
				if !exists {
					tIdx = len(nodes)
					tagIdx[normTag] = tIdx
					nodes = append(nodes, GraphNode{
						ID:    "tag:" + normTag,
						Label: "#" + normTag,
						Kind:  "tag",
					})
				}
				addEdge(srcIdx, tIdx, "tag")
			}
		}
	}

	// Filter to local hop neighborhood if requested
	if maxHops > 0 && focusIdx >= 0 {
		adj := make([][]int, len(nodes))
		for _, e := range edges {
			adj[e.Source] = append(adj[e.Source], e.Target)
			adj[e.Target] = append(adj[e.Target], e.Source)
		}
		dist := make(map[int]int)
		dist[focusIdx] = 0
		queue := []int{focusIdx}
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			if dist[u] >= maxHops {
				continue
			}
			for _, v := range adj[u] {
				if _, visited := dist[v]; !visited {
					dist[v] = dist[u] + 1
					queue = append(queue, v)
				}
			}
		}
		remap := make(map[int]int, len(dist))
		subNodes := make([]GraphNode, 0, len(dist))
		for oldIdx := range nodes {
			if _, ok := dist[oldIdx]; ok {
				remap[oldIdx] = len(subNodes)
				subNodes = append(subNodes, nodes[oldIdx])
			}
		}
		var subEdges []GraphEdge
		for _, e := range edges {
			nu, okU := remap[e.Source]
			nv, okV := remap[e.Target]
			if okU && okV {
				subEdges = append(subEdges, GraphEdge{Source: nu, Target: nv, Kind: e.Kind})
			}
		}
		nodes = subNodes
		edges = subEdges
	}

	for _, e := range edges {
		nodes[e.Source].Degree++
		nodes[e.Target].Degree++
	}
	orphans := 0
	for i := range nodes {
		if nodes[i].Kind == "note" && nodes[i].Degree == 0 {
			nodes[i].Orphan = true
			orphans++
		}
	}

	layoutGraphDeterministic(nodes, edges)
	out.Nodes = nodes
	out.Edges = edges
	out.OrphanCount = orphans
	return out, nil
}

func layoutGraphDeterministic(nodes []GraphNode, edges []GraphEdge) {
	n := len(nodes)
	if n == 0 {
		return
	}
	if n == 1 {
		nodes[0].X, nodes[0].Y = 0, 0
		return
	}
	px := make([]float64, n)
	py := make([]float64, n)
	activeIdx := -1
	for i, nd := range nodes {
		if nd.Active {
			activeIdx = i
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(nd.ID))
		seed := float64(h.Sum32()%1000) / 1000.0
		angle := 2*math.Pi*float64(i)/float64(n) + seed*0.35
		r := 0.55 + 0.25*seed
		px[i] = math.Cos(angle) * r
		py[i] = math.Sin(angle) * r
	}
	if activeIdx >= 0 {
		px[activeIdx], py[activeIdx] = 0, 0
	}

	k := math.Sqrt(4.0 / float64(n))
	temp := 0.35
	dx := make([]float64, n)
	dy := make([]float64, n)

	for step := 0; step < 56; step++ {
		for i := range n {
			dx[i], dy[i] = 0, 0
		}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				vx := px[i] - px[j]
				vy := py[i] - py[j]
				d2 := vx*vx + vy*vy
				if d2 < 1e-4 {
					vx, vy, d2 = 0.01, 0.01, 0.0002
				}
				d := math.Sqrt(d2)
				rep := (k * k) / d
				fx := (vx / d) * rep
				fy := (vy / d) * rep
				dx[i] += fx
				dy[i] += fy
				dx[j] -= fx
				dy[j] -= fy
			}
		}
		for _, e := range edges {
			vx := px[e.Source] - px[e.Target]
			vy := py[e.Source] - py[e.Target]
			d := math.Max(0.01, math.Hypot(vx, vy))
			att := (d * d) / k
			fx := (vx / d) * att
			fy := (vy / d) * att
			dx[e.Source] -= fx
			dy[e.Source] -= fy
			dx[e.Target] += fx
			dy[e.Target] += fy
		}
		// Gentle gravity toward center so orphan nodes stay neatly framed
		for i := range n {
			if i == activeIdx {
				px[i], py[i] = 0, 0
				continue
			}
			dx[i] -= px[i] * 0.18
			dy[i] -= py[i] * 0.18
			mag := math.Hypot(dx[i], dy[i])
			if mag > 0 {
				stepLen := math.Min(mag, temp)
				px[i] += (dx[i] / mag) * stepLen
				py[i] += (dy[i] / mag) * stepLen
			}
		}
		temp *= 0.93
	}

	maxAbs := 0.01
	for i := range n {
		maxAbs = max(maxAbs, math.Abs(px[i]), math.Abs(py[i]))
	}
	for i := range n {
		nodes[i].X = float32((px[i] / maxAbs) * 0.84)
		nodes[i].Y = float32((py[i] / maxAbs) * 0.82)
	}
}
