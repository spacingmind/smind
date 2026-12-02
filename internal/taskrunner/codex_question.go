package taskrunner

import (
	"context"
	"fmt"
	"strings"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/codex"
)

// BuildCodexQuestionRequest maps a Codex item/tool/requestUserInput request
// into the provider-agnostic QuestionRequest, enforcing daemon-side caps and
// secret detection on the full untrusted text before any truncation.
func BuildCodexQuestionRequest(req codex.UserInputRequest) QuestionRequest {
	qr := QuestionRequest{
		Source:      QuestionSourceCodex,
		NonBlocking: !req.Blocking(),
	}
	if len(req.Questions) == 0 || len(req.Questions) > maxQuestions {
		qr.Refuse = QuestionResolvedUnsupported
		return qr
	}
	seenIDs := make(map[string]bool, len(req.Questions))
	for i, in := range req.Questions {
		if strings.TrimSpace(in.Question) == "" {
			qr.Refuse = QuestionResolvedUnsupported
			qr.Questions = nil
			return qr
		}
		id := in.ID
		if id == "" {
			id = fmt.Sprintf("q%d", i)
		}
		if seenIDs[id] {
			qr.Refuse = QuestionResolvedUnsupported
			qr.Questions = nil
			return qr
		}
		seenIDs[id] = true

		qr.secret = qr.secret || in.IsSecret || mentionsSecret(in.Question) || mentionsSecret(in.Header)

		var cut bool
		q := Question{
			ID:         id,
			AllowOther: in.IsOther,
		}
		q.Text, cut = capQuestionText(in.Question, maxQuestionText)
		qr.Truncated = qr.Truncated || cut
		if in.Header != "" {
			q.Header, cut = capQuestionText(in.Header, maxQuestionHeader)
			qr.Truncated = qr.Truncated || cut
		}

		if len(in.Options) == 0 {
			q.Kind = QuestionText
		} else {
			q.Kind = QuestionSingle
			for j, opt := range in.Options {
				if j >= maxQuestionOptions {
					qr.Truncated = true
					break
				}
				if strings.TrimSpace(opt.Label) == "" {
					qr.Refuse = QuestionResolvedUnsupported
					qr.Questions = nil
					return qr
				}
				qr.secret = qr.secret || mentionsSecret(opt.Label) || mentionsSecret(opt.Description)
				o := QuestionOption{
					ID:   fmt.Sprintf("o%d", j),
					orig: opt.Label,
				}
				o.Label, cut = capQuestionText(opt.Label, maxOptionLabel)
				qr.Truncated = qr.Truncated || cut
				if opt.Description != "" {
					o.Description, cut = capQuestionText(opt.Description, maxOptionDesc)
					qr.Truncated = qr.Truncated || cut
				}
				q.Options = append(q.Options, o)
			}
		}
		qr.Questions = append(qr.Questions, q)
	}
	return qr
}

// CodexUserInputAnswers formats a validated human QuestionAnswer into Codex's
// {answers: {<questionId>: {answers: [string]}}} response shape, keyed by
// question id and carrying original (untruncated) option labels or typed text.
func CodexUserInputAnswers(qr QuestionRequest, a QuestionAnswer) codex.UserInputResponse {
	byQ := make(map[string]QuestionAnswerItem, len(a.Answers))
	for _, it := range a.Answers {
		byQ[it.QuestionID] = it
	}
	answers := make(map[string]codex.UserInputAnswer, len(qr.Questions))
	for _, q := range qr.Questions {
		it := byQ[q.ID]
		vals := make([]string, 0, len(it.OptionIDs)+1)
		for _, oid := range it.OptionIDs {
			for _, o := range q.Options {
				if o.ID == oid {
					if o.orig != "" {
						vals = append(vals, o.orig)
					} else {
						vals = append(vals, o.Label)
					}
					break
				}
			}
		}
		if t := strings.TrimSpace(it.Text); t != "" {
			vals = append(vals, t)
		}
		answers[q.ID] = codex.UserInputAnswer{Answers: vals}
	}
	return codex.UserInputResponse{Answers: answers}
}

// codexQuestionAdapter adapts a QuestionDecider to codex.QuestionPolicy.
type codexQuestionAdapter struct {
	decider QuestionDecider
}

// NewCodexQuestionPolicy adapts decider to codex.QuestionPolicy.
func NewCodexQuestionPolicy(decider QuestionDecider) codex.QuestionPolicy {
	return codexQuestionAdapter{decider: decider}
}

func (a codexQuestionAdapter) DecideUserInput(ctx context.Context, req codex.UserInputRequest) (codex.UserInputResponse, error) {
	qr := BuildCodexQuestionRequest(req)
	out, err := a.decider.DecideQuestion(ctx, qr)
	if !req.Blocking() {
		return codex.UserInputResponse{Answers: map[string]codex.UserInputAnswer{}}, nil
	}
	if err != nil {
		return codex.UserInputResponse{}, err
	}
	if out.Answer.Action != QuestionActionAnswer {
		return codex.UserInputResponse{}, &codex.DeclineError{Note: out.Answer.Note}
	}
	return CodexUserInputAnswers(qr, out.Answer), nil
}

func (a codexQuestionAdapter) DecideMcpElicitation(ctx context.Context, req acp.ElicitationRequest) (acp.ElicitationResponse, error) {
	return decideFormElicitation(ctx, a.decider, QuestionSourceMCP, req)
}
