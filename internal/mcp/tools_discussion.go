package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/webauth"
)

func (s *Server) registerDiscussionTool() {
	s.impl.AddTool(mcp.NewTool("memory_discussion",
		mcp.WithDescription("Take part in a discussion (a note type: discussion of a team's roles and the project's people, docs/discussions.md). read: the topic, status, roles with their levels and the messages after since (the last limit without it), with next to read on from. wait: as read, but blocks up to timeout_s for a new message; with for, a resident role's or yours, for one that mentions it. post: write text as as (your token's identity is stamped beside it); @role mentions it and may wake its agent; a first line /task @role title, /decide text or /close summary gives a task, writes a decision, closes. status: open, paused or closed (the chair only)."),
		mcp.WithString("path", mcp.Required(), mcp.Description("The discussion's note.")),
		mcp.WithString("action", mcp.Description("read (default), wait, post or status.")),
		mcp.WithString("as", mcp.Description("post, status: the role of the discussion's team you speak as, or your token's account (the default without a team).")),
		mcp.WithString("text", mcp.Description("post: the message, Markdown.")),
		mcp.WithString("reply_to", mcp.Description("post: the id of the message it answers.")),
		mcp.WithString("priority", mcp.Description("post: low, normal (default) or high.")),
		mcp.WithString("since", mcp.Description("read, wait: a message's id (next); the messages after it.")),
		mcp.WithNumber("limit", mcp.Description("read, wait: messages at most (default 50, at most 200).")),
		mcp.WithNumber("timeout_s", mcp.Description("wait: seconds (default 25, at most 55).")),
		mcp.WithString("for", mcp.Description("wait: the resident role you listen as, or your account; a message that mentions it ends the wait.")),
		mcp.WithString("status", mcp.Description("status: open, paused or closed.")),
	), s.handleDiscussion)
}

func (s *Server) handleDiscussion(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	tok, errRes := s.authorizeRead(ctx)
	if errRes != nil {
		return errRes, nil
	}
	rel, err := s.vault.Rel(req.GetString("path", ""))
	if err != nil {
		return mcp.NewToolResultErrorFromErr("invalid path", err), nil
	}
	if !tok.AllowsPath(rel) || s.pathInHiddenProject(rel) {
		return mcp.NewToolResultErrorf("path %q is outside the token's project scope %q", rel, tok.ScopeLabel()), nil
	}
	d, err := s.loadDiscussion(rel)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	since := strings.TrimSpace(req.GetString("since", ""))
	if since != "" && !discussion.ValidID(since) {
		return mcp.NewToolResultErrorf("since %q: the id of a message (next)", since), nil
	}
	limit := clampLimit(int(req.GetFloat("limit", 0)))
	action := strings.TrimSpace(req.GetString("action", "read"))
	switch action {
	case "", "read":
		page, err := s.discussionPage(d, since, limit)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultJSON(page)
	case "wait":
		timeout := req.GetFloat("timeout_s", 25)
		timeout = min(max(timeout, 1), 55)
		role := strings.TrimSpace(req.GetString("for", ""))
		if role != "" && !slices.Contains(d.spec.Resident, role) {
			if me, _ := s.accountOf(tok); me == "" || role != me {
				return mcp.NewToolResultErrorf("for %q: no resident role of the discussion (%s), nor your token's account", role, strings.Join(d.spec.Resident, ", ")), nil
			}
		}
		page, err := s.waitDiscussion(ctx, d, role, since, limit, time.Duration(timeout*float64(time.Second)))
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultJSON(page)
	case "post", "status":
	default:
		return mcp.NewToolResultErrorf("action %q: read, wait, post or status", action), nil
	}
	// A post writes the note of the day; a change of status the
	// discussion's note.
	target := d.spec.Path
	if action == "post" {
		target = discussion.DayPath(d.spec.Messages.Folder, time.Now())
	}
	wtok, errRes := s.authorizeWrite(ctx, target)
	if errRes != nil {
		return errRes, nil
	}
	if errRes := s.checkWriteLimits(ctx, wtok, len(req.GetString("text", ""))); errRes != nil {
		return errRes, nil
	}
	// A decision and a closing write the discussion's note too.
	if cmd, ok, _ := discussion.ParseCommand(req.GetString("text", "")); action == "post" && ok && cmd.Kind != discussion.CmdTask {
		if _, errRes := s.authorizeWrite(ctx, d.spec.Path); errRes != nil {
			return errRes, nil
		}
	}
	as := strings.TrimSpace(req.GetString("as", ""))
	switch role, err := s.runRole(wtok, d.spec.Team); {
	case err != nil:
		return mcp.NewToolResultError(err.Error()), nil
	case role != "":
		// The agent of a team's run speaks as its role, whatever it
		// names.
		as = role
	}
	author, errRes := s.discussionAuthor(d, wtok, as)
	if errRes != nil {
		return errRes, nil
	}
	w := discussionWriter{tok: wtok}
	if action == "status" {
		if err := s.setDiscussionStatus(ctx, w, d, author, strings.TrimSpace(req.GetString("status", ""))); err != nil {
			return discussionToolError(err), nil
		}
		return mcp.NewToolResultJSON(map[string]any{"path": d.spec.Path, "status": strings.TrimSpace(req.GetString("status", ""))})
	}
	m, wake, err := s.postDiscussion(ctx, w, d, author, req.GetString("text", ""), strings.TrimSpace(req.GetString("reply_to", "")), req.GetString("priority", ""))
	if err != nil {
		return discussionToolError(err), nil
	}
	return mcp.NewToolResultJSON(map[string]any{"path": d.spec.Path, "message": m, "wake": wake})
}

func discussionToolError(err error) *mcp.CallToolResult {
	var de *discussion.Error
	if errors.As(err, &de) {
		return mcp.NewToolResultError(de.Msg)
	}
	return mcp.NewToolResultError(err.Error())
}

// roleNames are the roles of a roster that write, in order.
func roleNames(r discussion.Roster) []string {
	var out []string
	for n, level := range r.Roles {
		if level >= discussion.LevelMember {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// discussionAuthor is who a token speaks as in d: the role as names, or
// the person of the token's account (as its name, or nothing in a
// discussion without a team), the token stamped beside them.
func (s *Server) discussionAuthor(d discussionView, tok *auth.Token, as string) (discussion.Author, *mcp.CallToolResult) {
	if author, ok := d.roster.Role(as, tokenIdentity(tok)); ok && as != "" {
		return author, nil
	}
	me, owner := s.accountOf(tok)
	if me != "" && (as == me || (as == "" && d.spec.Team == "")) {
		author := d.roster.Person(me, owner)
		author.By = tokenIdentity(tok)
		return author, nil
	}
	yours := ""
	if me != "" {
		yours = ", or your token's account " + me
	}
	switch {
	case d.spec.Team == "" && me == "":
		return discussion.Author{}, mcp.NewToolResultError("a discussion without a team takes the messages of people: from the web UI, or with a token an account owns, which speaks as that account; this token belongs to no account, or is a run's")
	case d.spec.Team == "":
		return discussion.Author{}, mcp.NewToolResultErrorf("as %q: a discussion without a team has no roles: leave as out, or give your token's account %s", as, me)
	case as == "":
		return discussion.Author{}, mcp.NewToolResultErrorf("as: the role you speak as, one of the discussion's (%s)%s", strings.Join(roleNames(d.roster), ", "), yours)
	}
	return discussion.Author{}, mcp.NewToolResultErrorf("as %q: no role of the discussion (%s)%s", as, strings.Join(roleNames(d.roster), ", "), yours)
}

// accountOf is the name of the enabled web account that owns tok, and
// whether it is an owner of the installation: "" for a token no account
// owns (the CLI's) or a run's, which speak as roles only.
func (s *Server) accountOf(tok *auth.Token) (string, bool) {
	if tok == nil || tok.OwnerUserID == "" || tok.Kind == auth.KindRun || s.accounts == nil {
		return "", false
	}
	for _, a := range s.accounts() {
		if a.Principal.UserID == tok.OwnerUserID {
			return a.Name, a.Principal.Role == webauth.RoleOwner
		}
	}
	return "", false
}

// runRole is the role a run token speaks as in a discussion of team: the
// one a discussion woke, or the task's. "" for another token, and for the
// run of no team's; an error for a run of another team.
func (s *Server) runRole(tok *auth.Token, team string) (string, error) {
	if tok == nil || tok.Kind != auth.KindRun || tok.RunID == "" || s.pipelines == nil {
		return "", nil
	}
	run, err := s.pipelines.Runner().Store().Run(tok.RunID)
	if err != nil {
		return "", fmt.Errorf("the run of this token: %w", err)
	}
	if run.Team == "" {
		return "", nil
	}
	if run.Team != team {
		return "", fmt.Errorf("this token is of a run of the team %s: it does not speak in a discussion of another", run.Team)
	}
	if run.Task != "" {
		t, _, err := s.fleetRead(run.Task)
		if err != nil {
			return "", fmt.Errorf("the task of this token's run: %w", err)
		}
		return t.Assignee, nil
	}
	var in struct {
		Role string `json:"role"`
	}
	if json.Unmarshal(run.Input, &in) != nil || in.Role == "" {
		return "", errors.New("this token is of a run of the team without a role: it does not speak for one")
	}
	return in.Role, nil
}
