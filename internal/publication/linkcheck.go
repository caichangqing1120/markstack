package publication

import (
	"net/url"
	"os"
)

// LocalLinkDep records the existence observed for a file-backed local link
// target so the IR cache can revalidate link results on hits.
type LocalLinkDep struct {
	Dest   string
	Exists bool
}

// LocalLinkChecker resolves local Markdown links against the document root.
// The shell supplies the workspace path resolver and heading helpers so this
// package stays independent of editor parsing.
type LocalLinkChecker struct {
	Root, DocPath string
	Record        bool
	Resolve       func(root, docPath, link string) (string, error)
	Anchors       func() map[string]bool
	Slug          func(string) string
	Deps          []LocalLinkDep
	handle        *os.Root
	anchors       map[string]bool
	seen          map[string]bool
}

func (c *LocalLinkChecker) Close() {
	if c.handle != nil {
		c.handle.Close()
		c.handle = nil
	}
}

func (c *LocalLinkChecker) fileExists(uPath string) bool {
	if c.Resolve == nil {
		return false
	}
	rel, err := c.Resolve(c.Root, c.DocPath, uPath)
	if err != nil {
		return false
	}
	if c.handle == nil {
		c.handle, err = os.OpenRoot(c.Root)
		if err != nil {
			return false
		}
	}
	_, err = c.handle.Stat(rel)
	return err == nil
}

func (c *LocalLinkChecker) Exists(dest string) bool {
	u, err := url.Parse(dest)
	if err != nil {
		return false
	}
	if u.Path == "" {
		if c.anchors == nil {
			c.anchors = map[string]bool{}
			if c.Anchors != nil {
				for anchor := range c.Anchors() {
					c.anchors[anchor] = true
				}
			}
		}
		return u.Fragment == "" || c.anchors[u.Fragment] || (c.Slug != nil && c.anchors[c.Slug(u.Fragment)])
	}
	ok := c.fileExists(u.Path)
	if c.Record && !c.seen[dest] {
		if c.seen == nil {
			c.seen = map[string]bool{}
		}
		c.seen[dest] = true
		c.Deps = append(c.Deps, LocalLinkDep{Dest: dest, Exists: ok})
	}
	return ok
}

func (c *LocalLinkChecker) Matches(deps []LocalLinkDep) bool {
	for _, dep := range deps {
		u, err := url.Parse(dep.Dest)
		if err != nil || u.Path == "" || c.fileExists(u.Path) != dep.Exists {
			return false
		}
	}
	return true
}
