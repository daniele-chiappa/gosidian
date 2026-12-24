package mcp

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/gitsync"
)

// benchWorkVault is benchVault with what the tools of the work read: in each
// project a hundred handoffs, five of them pending, and a hundred
// attachments, half of them linked by a note; in p0 a team and three hundred
// tasks, fifty of them open.
func benchWorkVault(b *testing.B) *Server {
	b.Helper()
	s := benchVault(b)
	s.SetWriteLimits(1<<30, 0)
	write := func(rel, content string) {
		p := filepath.Join(s.vault.Root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	for p := range 10 {
		var links strings.Builder
		for i := range 100 {
			status := "done"
			if i < 5 {
				status = "pending"
			}
			write(fmt.Sprintf("p%d/handoffs/20261101-1000%02d-a-to-b.md", p, i), fmt.Sprintf(
				"---\ntitle: Handoff a → b\ntype: handoff\nstatus: %s\nfrom_agent: a\nto_agent: b\ncreated: 2026-11-01T10:00:%02dZ\ncreated_by: x@1\ntags: [type:handoff, status:%s]\n---\n\n# Handoff a → b\n\n## Summary\n\n%s\n",
				status, i%60, status, strings.Repeat("What was done, and what is left. ", 10)))
			name := fmt.Sprintf("%016x.txt", p*1000+i)
			write(fmt.Sprintf("p%d/attachments/%s", p, name), name)
			if i%2 == 0 {
				fmt.Fprintf(&links, "[%s](/vault-files/p%d/attachments/%s)\n", name, p, name)
			}
		}
		write(fmt.Sprintf("p%d/files.md", p), "---\ntitle: Files\n---\n# Files\n\n"+links.String())
	}
	write("p0/squadra.md", strings.ReplaceAll(strings.ReplaceAll(testFleetTeam, "[p,", "[p0,"), "p/kb", "p0/kb"))
	for i := range 300 {
		status := "completed"
		if i < 50 {
			status = "submitted"
		}
		write(fmt.Sprintf("p0/tasks/20261101-1000%02d-task-%d.md", i%60, i), strings.ReplaceAll(fleetTask(status, ""), "[[p/", "[[p0/"))
	}
	if err := s.vault.ScanInto(s.index); err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkWorkTools(b *testing.B) {
	s := benchWorkVault(b)
	ctx := context.Background()
	b.Run("PendingHandoffs", func(b *testing.B) { benchCall(b, s.handlePendingHandoffs, map[string]any{"project": "p0"}) })
	b.Run("AllHandoffs", func(b *testing.B) {
		benchCall(b, s.handlePendingHandoffs, map[string]any{"project": "p0", "status": "all"})
	})
	b.Run("OpenTasks", func(b *testing.B) { benchCall(b, s.handleTasks, map[string]any{"project": "p0"}) })
	b.Run("Plans", func(b *testing.B) { benchCall(b, s.handlePlans, map[string]any{"project": "p0"}) })
	b.Run("Skills", func(b *testing.B) { benchCall(b, s.handleSkills, map[string]any{"project": "p0"}) })
	b.Run("Pinned", func(b *testing.B) { benchCall(b, s.handlePinned, map[string]any{"project": "p0"}) })
	b.Run("Stale", func(b *testing.B) {
		benchCall(b, s.handleStale, map[string]any{"project": "p0", "older_than": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	})
	b.Run("AttachmentsVault", func(b *testing.B) { benchCall(b, s.handleListAttachments, map[string]any{}) })
	b.Run("AttachmentsProject", func(b *testing.B) { benchCall(b, s.handleListAttachments, map[string]any{"project": "p0"}) })
	b.Run("AttachmentInfo", func(b *testing.B) {
		benchCall(b, s.handleAttachmentInfo, map[string]any{"path": "p0/attachments/0000000000000002.txt"})
	})
	b.Run("GCDryRun", func(b *testing.B) {
		benchCall(b, s.handleGCAttachments, map[string]any{"project": "p0", "min_age_hours": 0.0})
	})
	b.Run("Lint", func(b *testing.B) { benchCall(b, s.handleLint, map[string]any{"project": "p0"}) })
	data := base64.StdEncoding.EncodeToString([]byte("---\ntitle: In\n---\n# In\n\nA note that came in.\n"))
	b.Run("IngestNote", func(b *testing.B) {
		benchCall(b, s.handleIngest, map[string]any{"project": "p0", "filename": "in.md", "data": data, "overwrite": true})
	})
	b.Run("TaskHeartbeat", func(b *testing.B) {
		const rel = "p0/tasks/20261101-100001-task-1.md"
		if res, err := s.handleTaskClaim(ctx, call(map[string]any{"path": rel})); err != nil || res.IsError {
			b.Fatalf("claim: %v %+v", err, res)
		}
		benchCall(b, s.handleTaskHeartbeat, map[string]any{"path": rel})
	})
	b.Run("TaskCreate", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			args := map[string]any{"project": "p0", "team": "p0/squadra", "assignee": "dev", "title": fmt.Sprintf("one more %d", i)}
			if res, err := s.handleTaskCreate(ctx, call(args)); err != nil || res.IsError {
				b.Fatalf("%v %+v", err, res)
			}
		}
	})
	b.Run("Versions", func(b *testing.B) {
		if _, err := exec.LookPath("git"); err != nil {
			b.Skip("git not available")
		}
		g := gitsync.New(s.vault.Root, config.GitConfig{Enabled: true, Branch: "main", AuthorName: "Gosidian", AuthorEmail: "gosidian@localhost", Debounce: time.Hour})
		gctx, cancel := context.WithCancel(ctx)
		b.Cleanup(cancel)
		if err := g.Start(gctx); err != nil {
			b.Fatal(err)
		}
		if err := g.CommitWrites(); err != nil {
			b.Fatal(err)
		}
		s.SetGit(g)
		defer s.SetGit(nil)
		b.ResetTimer()
		benchCall(b, s.handleVersions, map[string]any{"path": "p0/read.md"})
	})
}
