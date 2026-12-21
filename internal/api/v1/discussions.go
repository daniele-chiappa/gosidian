package v1

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/webauth"
)

// Discussions are the discussions of the teams (IMP-265) for the people of
// the web UI: the MCP server, so that a person's message goes through the
// rules and the writes of an agent's. owner says the person is an owner of
// the installation, who speaks at level 100.
type Discussions interface {
	DiscussionRead(ctx context.Context, person string, owner bool, rel, since string, limit int) (discussion.Page, error)
	DiscussionPost(ctx context.Context, person string, owner bool, rel, text, re, priority string) (discussion.Message, any, error)
	DiscussionStatus(ctx context.Context, person string, owner bool, rel, status string) error
	// DiscussionSeen says the person has the discussion open in sight: a
	// mention does not tell them for a while.
	DiscussionSeen(ctx context.Context, person, rel string) error
}

// handleDiscussion serves /api/v1/discussions: GET ?path=&since=&limit=
// reads, POST {path, text, reply_to, priority} writes a message, POST
// {path, status} pauses, opens or closes, POST {path, seen: true} says the
// person has it open in sight (reading is enough).
func (r *Router) handleDiscussion(w http.ResponseWriter, req *http.Request) {
	if r.deps.Discussions == nil {
		WriteError(w, http.StatusNotFound, CodeNotFound, "discussions are off")
		return
	}
	user := UserFromContext(req.Context())
	if user == nil {
		WriteError(w, http.StatusUnauthorized, CodeAuthTokenInvalid, "sign in")
		return
	}
	owner := user.Role == webauth.RoleOwner
	switch req.Method {
	case http.MethodGet:
		rel, ok := r.discussionNote(w, req, req.URL.Query().Get("path"))
		if !ok {
			return
		}
		limit, _ := strconv.Atoi(req.URL.Query().Get("limit"))
		page, err := r.deps.Discussions.DiscussionRead(req.Context(), user.Username, owner, rel, req.URL.Query().Get("since"), limit)
		if err != nil {
			writeDiscussionError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, discussionPageView{Page: page, HTML: r.discussionHTML(req, rel, page.Messages...)})
	case http.MethodPost:
		var body struct {
			Path     string `json:"path"`
			Text     string `json:"text"`
			ReplyTo  string `json:"reply_to"`
			Priority string `json:"priority"`
			Status   string `json:"status"`
			Seen     bool   `json:"seen"`
		}
		if err := DecodeJSON(req, &body); err != nil {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
			return
		}
		rel, ok := r.discussionNote(w, req, body.Path)
		if !ok {
			return
		}
		if body.Seen {
			if err := r.deps.Discussions.DiscussionSeen(req.Context(), user.Username, rel); err != nil {
				writeDiscussionError(w, err)
				return
			}
			WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "seen": true})
			return
		}
		if denyGuestWrite(w, user) || r.denyWriteProject(w, user.principal(), projectOf(rel)) {
			return
		}
		if body.Status != "" {
			if err := r.deps.Discussions.DiscussionStatus(req.Context(), user.Username, owner, rel, strings.TrimSpace(body.Status)); err != nil {
				writeDiscussionError(w, err)
				return
			}
			WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "status": body.Status})
			return
		}
		m, wake, err := r.deps.Discussions.DiscussionPost(req.Context(), user.Username, owner, rel, body.Text, strings.TrimSpace(body.ReplyTo), body.Priority)
		if err != nil {
			writeDiscussionError(w, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"path": rel, "message": m, "wake": wake, "html": r.discussionHTML(req, rel, m)})
	default:
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
	}
}

// discussionPageView is a discussion's page for the web UI, with each
// message's Markdown made HTML.
type discussionPageView struct {
	discussion.Page
	HTML map[string]string `json:"html,omitempty"`
}

// discussionHTML is the HTML of msgs' Markdown by their ids, as a note's
// (its links to notes resolved for the person, from the discussion's
// project), for the web UI to sanitize and show; MCP reads keep the text
// alone. The text goes after a line of its own, so that a message that
// starts with --- is no frontmatter.
func (r *Router) discussionHTML(req *http.Request, rel string, msgs ...discussion.Message) map[string]string {
	if r.deps.Renderer == nil || len(msgs) == 0 {
		return nil
	}
	resolver := previewResolver{r: r, p: principalFromContext(req), note: rel}
	out := make(map[string]string, len(msgs))
	for _, m := range msgs {
		if html, err := r.deps.Renderer.Render([]byte("\n"+m.Text), resolver); err == nil {
			out[m.ID] = html
		}
	}
	return out
}

// discussionNote is the discussion's note the request names, if the person
// sees it.
func (r *Router) discussionNote(w http.ResponseWriter, req *http.Request, rel string) (string, bool) {
	rel = strings.Trim(strings.TrimSpace(rel), "/")
	if rel == "" || !strings.HasSuffix(rel, ".md") {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "path names the discussion's note, a path ending in .md")
		return "", false
	}
	clean, err := r.deps.Vault.Rel(rel)
	if err != nil || !r.canSee(principalFromContext(req), clean) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "no such note")
		return "", false
	}
	return clean, true
}

func writeDiscussionError(w http.ResponseWriter, err error) {
	var de *discussion.Error
	if !errors.As(err, &de) {
		WriteError(w, http.StatusInternalServerError, CodeServerInternal, err.Error())
		return
	}
	code := CodeValidationFormat
	switch de.Status {
	case http.StatusNotFound:
		code = CodeNotFound
	case http.StatusForbidden:
		code = CodeAuthForbidden
	case http.StatusConflict:
		code = CodeConflict
	}
	WriteError(w, de.Status, code, de.Msg)
}
