package mods

import (
	"context"

	"zlauncher/internal/modrinth"
)

// Identify fills ProjectID, Title, IconURL and VersionNumber from the cache, then asks Modrinth
// for the rest in one batch. Any Modrinth error leaves the cache-only result in place.
func Identify(ctx context.Context, c *modrinth.Client, cache *Cache, list []Mod) []Mod {
	out, _ := identify(ctx, c, cache, list)
	return out
}

// IdentifyStrict is Identify, but returns the Modrinth error instead of a partial result.
func IdentifyStrict(ctx context.Context, c *modrinth.Client, cache *Cache, list []Mod) ([]Mod, error) {
	return identify(ctx, c, cache, list)
}

func identify(ctx context.Context, c *modrinth.Client, cache *Cache, list []Mod) ([]Mod, error) {
	out := make([]Mod, len(list))
	copy(out, list)

	var missing []string
	for i := range out {
		if info, ok := cache.Get(out[i].SHA1); ok {
			applyInfo(&out[i], info)
		} else if out[i].SHA1 != "" {
			missing = append(missing, out[i].SHA1)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}

	versions, err := c.VersionsByHashes(ctx, missing)
	if err != nil {
		return out, err
	}
	var projectIDs []string
	seen := map[string]bool{}
	for _, v := range versions {
		if !seen[v.ProjectID] {
			seen[v.ProjectID] = true
			projectIDs = append(projectIDs, v.ProjectID)
		}
	}
	projects, err := c.Projects(ctx, projectIDs)
	if err != nil {
		return out, err
	}
	titles := map[string]modrinth.Project{}
	for _, p := range projects {
		titles[p.ID] = p
	}

	for i := range out {
		v, ok := versions[out[i].SHA1]
		if !ok {
			continue
		}
		p := titles[v.ProjectID]
		info := Info{ProjectID: v.ProjectID, Title: p.Title, IconURL: p.IconURL, VersionNumber: v.VersionNumber}
		_ = cache.Put(out[i].SHA1, info) // cache is best effort
		applyInfo(&out[i], info)
	}
	return out, nil
}

func applyInfo(m *Mod, info Info) {
	m.ProjectID = info.ProjectID
	m.Title = info.Title
	m.IconURL = info.IconURL
	m.VersionNumber = info.VersionNumber
}

// PickVersion returns the newest accepted release, or the newest accepted version of any type
// when no release is accepted. A nil accept accepts everything.
func PickVersion(vs []modrinth.Version, accept func(modrinth.Version) bool) (modrinth.Version, bool) {
	var release, newest *modrinth.Version
	for i := range vs {
		v := vs[i]
		if accept != nil && !accept(v) {
			continue
		}
		if newest == nil || v.DatePublished.After(newest.DatePublished) {
			newest = &v
		}
		if v.VersionType == "release" && (release == nil || v.DatePublished.After(release.DatePublished)) {
			release = &v
		}
	}
	if release != nil {
		return *release, true
	}
	if newest != nil {
		return *newest, true
	}
	return modrinth.Version{}, false
}
