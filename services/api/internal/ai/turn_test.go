package ai

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"
)

// Gemini 3 rejects a tool round whose function calls come back without their thought
// signatures, which is what broke every chat that used a tool.
func TestTurnRoundKeepsThoughtSignaturesForReplay(t *testing.T) {
	signature := []byte("sig-for-first-call")
	late := []byte("late-signature")
	var round turnRound
	var streamed strings.Builder
	chunks := []*genai.GenerateContentResponse{
		{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{
			{Text: "thinking out loud", Thought: true},
			{FunctionCall: &genai.FunctionCall{Name: "get_team_profile", Args: map[string]any{}}, ThoughtSignature: signature},
			{FunctionCall: &genai.FunctionCall{Name: "get_recent_training", Args: map[string]any{}}},
		}}}}},
		{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{
			{Text: "Let me check."},
		}}}}},
		// Streaming can deliver a signature on an otherwise empty part.
		{Candidates: []*genai.Candidate{{FinishReason: genai.FinishReasonStop, Content: &genai.Content{Parts: []*genai.Part{
			{ThoughtSignature: late},
			{},
		}}}}},
	}
	for _, chunk := range chunks {
		round.add(chunk, func(text string) { streamed.WriteString(text) })
	}
	if len(round.calls) != 2 || round.finish != genai.FinishReasonStop {
		t.Fatalf("calls=%d finish=%q", len(round.calls), round.finish)
	}
	if streamed.String() != "Let me check." {
		t.Fatalf("thought text leaked to the coach: %q", streamed.String())
	}
	if len(round.parts) != 3 {
		t.Fatalf("replayed parts = %d, want 3 (no thoughts, no empty parts)", len(round.parts))
	}
	if !bytes.Equal(round.parts[0].ThoughtSignature, signature) {
		t.Fatal("the first function call lost its thought signature")
	}
	if !bytes.Equal(round.parts[2].ThoughtSignature, late) {
		t.Fatal("a late signature must ride on the preceding part")
	}
	for index, part := range round.parts {
		raw, err := json.Marshal(part)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), `"text"`) && !strings.Contains(string(raw), `"functionCall"`) {
			t.Fatalf("part %d has no data and would be rejected: %s", index, raw)
		}
	}
}

func TestNextTrainingDaysUsesTheTeamsWeekdays(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// Tuesday 22 September 2026, late evening in Jakarta (already Tuesday afternoon in UTC).
	now := time.Date(2026, 9, 22, 23, 50, 0, 0, jakarta)
	got := strings.Join(nextTrainingDays(now, []string{"TUESDAY", "THURSDAY"}, 3), ", ")
	if got != "Thursday 24 September, Tuesday 29 September, Thursday 1 October" {
		t.Fatalf("got %q", got)
	}
	if len(nextTrainingDays(now, nil, 3)) != 0 {
		t.Fatal("no usual days means no suggestions")
	}
}
