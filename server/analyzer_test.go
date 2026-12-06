package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/QuaziBit/job-matcher-go/config"
)

// ── parseLLMResponse ──────────────────────────────────────────────────────────

func TestParseLLMResponse_ValidJSON(t *testing.T) {
	raw := `{"score": 4, "matched_skills": ["Python", "Docker"], "missing_skills": [{"skill": "Kubernetes", "severity": "major"}], "reasoning": "Good match."}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Score != 4 {
		t.Errorf("expected score 4, got %d", a.Score)
	}
	if len(a.MatchedSkills) != 2 {
		t.Errorf("expected 2 matched skills, got %d", len(a.MatchedSkills))
	}
	if len(a.MissingSkills) != 1 {
		t.Errorf("expected 1 missing skill, got %d", len(a.MissingSkills))
	}
	if a.MissingSkills[0].Skill != "Kubernetes" {
		t.Errorf("expected Kubernetes, got %s", a.MissingSkills[0].Skill)
	}
}

func TestParseLLMResponse_StripsFences(t *testing.T) {
	raw := "```json\n{\"score\": 3, \"matched_skills\": [], \"missing_skills\": [], \"reasoning\": \"ok\"}\n```"
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Score != 3 {
		t.Errorf("expected score 3, got %d", a.Score)
	}
}

func TestParseLLMResponse_InvalidScore(t *testing.T) {
	raw := `{"score": 9, "matched_skills": [], "missing_skills": [], "reasoning": "bad"}`
	_, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err == nil {
		t.Error("expected error for score 9")
	}
}

func TestParseLLMResponse_ScoreZeroInvalid(t *testing.T) {
	raw := `{"score": 0, "matched_skills": [], "missing_skills": [], "reasoning": "bad"}`
	_, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err == nil {
		t.Error("expected error for score 0")
	}
}

func TestParseLLMResponse_NoJSON(t *testing.T) {
	_, err := parseLLMResponse("no json here at all", "", modeConfigs["detailed"])
	if err == nil {
		t.Error("expected error for response with no JSON")
	}
}

func TestParseLLMResponse_JSONEmbeddedInProse(t *testing.T) {
	raw := `Here is my eval: {"score": 4, "matched_skills": ["Go"], "missing_skills": [], "reasoning": "Good."} Done.`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Score != 4 {
		t.Errorf("expected score 4, got %d", a.Score)
	}
}

func TestParseLLMResponse_FlatMissingSkillsAccepted(t *testing.T) {
	raw := `{"score": 3, "matched_skills": ["Python"], "missing_skills": ["Kubernetes", "Terraform"], "reasoning": "ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.MissingSkills) != 2 {
		t.Errorf("expected 2 missing skills, got %d", len(a.MissingSkills))
	}
	if a.MissingSkills[0].Skill != "Kubernetes" {
		t.Errorf("expected Kubernetes, got %s", a.MissingSkills[0].Skill)
	}
	// Flat strings default to minor
	if a.MissingSkills[0].Severity != "minor" {
		t.Errorf("expected severity minor for flat string, got %s", a.MissingSkills[0].Severity)
	}
}

func TestParseLLMResponse_AllScoreBoundaries(t *testing.T) {
	for _, score := range []int{1, 2, 3, 4, 5} {
		raw, _ := json.Marshal(map[string]interface{}{
			"score": score, "matched_skills": []string{},
			"missing_skills": []interface{}{}, "reasoning": "ok",
		})
		a, err := parseLLMResponse(string(raw), "", modeConfigs["detailed"])
		if err != nil {
			t.Errorf("score %d should be valid, got error: %v", score, err)
		}
		if a.Score != score {
			t.Errorf("expected score %d, got %d", score, a.Score)
		}
	}
}

// ── keywordBoost ──────────────────────────────────────────────────────────────

func TestKeywordBoost_ClearanceUpgradedToBlocker(t *testing.T) {
	skills := []MissingSkill{{Skill: "Active TS/SCI Clearance", Severity: "minor"}}
	result := keywordBoost(skills, "Must have active clearance to apply")
	if result[0].Severity != "blocker" {
		t.Errorf("expected blocker, got %s", result[0].Severity)
	}
}

func TestKeywordBoost_YearsRequirementUpgraded(t *testing.T) {
	skills := []MissingSkill{{Skill: "7 years of experience", Severity: "major"}}
	result := keywordBoost(skills, "Requires 7+ years of software development experience")
	if result[0].Severity != "blocker" {
		t.Errorf("expected blocker, got %s", result[0].Severity)
	}
}

func TestKeywordBoost_NoJDPreservesExistingSeverity(t *testing.T) {
	skills := []MissingSkill{{Skill: "Terraform", Severity: "major"}}
	result := keywordBoost(skills, "")
	if result[0].Severity != "major" {
		t.Errorf("expected major preserved, got %s", result[0].Severity)
	}
}

func TestKeywordBoost_NonBlockerSkillUnchanged(t *testing.T) {
	skills := []MissingSkill{{Skill: "Nice-to-have Ansible", Severity: "minor"}}
	result := keywordBoost(skills, "Experience with Ansible is a plus")
	if result[0].Severity != "minor" {
		t.Errorf("expected minor preserved, got %s", result[0].Severity)
	}
}

// ── computeAdjustedScore ──────────────────────────────────────────────────────

func TestComputeAdjustedScore_NoGapsNoChange(t *testing.T) {
	adj, breakdown := computeAdjustedScore(5, []MissingSkill{})
	if adj != 5 {
		t.Errorf("expected 5, got %d", adj)
	}
	if breakdown.TotalPenalty != 0 {
		t.Errorf("expected 0 total penalty, got %d", breakdown.TotalPenalty)
	}
}

func TestComputeAdjustedScore_BlockerReducesScore(t *testing.T) {
	missing := []MissingSkill{{Skill: "TS/SCI Clearance", Severity: "blocker"}}
	adj, breakdown := computeAdjustedScore(4, missing)
	if adj >= 4 {
		t.Errorf("expected adjusted < 4, got %d", adj)
	}
	if breakdown.BlockerPenalty != 2 {
		t.Errorf("expected blocker penalty 2, got %d", breakdown.BlockerPenalty)
	}
}

func TestComputeAdjustedScore_NeverBelowOne(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "Clearance", Severity: "blocker"},
		{Skill: "10 years exp", Severity: "blocker"},
		{Skill: "K8s", Severity: "major"},
	}
	adj, _ := computeAdjustedScore(2, missing)
	if adj < 1 {
		t.Errorf("adjusted score should never be below 1, got %d", adj)
	}
}

func TestComputeAdjustedScore_TwoMinorsGivePenalty(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "A", Severity: "minor"},
		{Skill: "B", Severity: "minor"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	if breakdown.MinorPenalty != 1 {
		t.Errorf("expected minor penalty 1 for 2 minors, got %d", breakdown.MinorPenalty)
	}
}

func TestComputeAdjustedScore_OneMinorNoPenalty(t *testing.T) {
	missing := []MissingSkill{{Skill: "A", Severity: "minor"}}
	_, breakdown := computeAdjustedScore(5, missing)
	if breakdown.MinorPenalty != 0 {
		t.Errorf("expected minor penalty 0 for 1 minor, got %d", breakdown.MinorPenalty)
	}
}

func TestComputeAdjustedScore_CountPenaltyAboveSix(t *testing.T) {
	var missing []MissingSkill
	for i := 0; i < 7; i++ {
		missing = append(missing, MissingSkill{Skill: "skill", Severity: "minor"})
	}
	_, breakdown := computeAdjustedScore(5, missing)
	if breakdown.CountPenalty != 1 {
		t.Errorf("expected count penalty 1 for 7 gaps, got %d", breakdown.CountPenalty)
	}
}

func TestComputeAdjustedScore_BlockerCapAt3(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "A", Severity: "blocker"},
		{Skill: "B", Severity: "blocker"},
		{Skill: "C", Severity: "blocker"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	if breakdown.BlockerPenalty > 3 {
		t.Errorf("blocker penalty should be capped at 3, got %d", breakdown.BlockerPenalty)
	}
}

func TestComputeAdjustedScore_MajorCapAt2(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "A", Severity: "major"},
		{Skill: "B", Severity: "major"},
		{Skill: "C", Severity: "major"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	if breakdown.MajorPenalty > 2 {
		t.Errorf("major penalty should be capped at 2, got %d", breakdown.MajorPenalty)
	}
}

// ── penaltyForSkill (Task 1.3) ────────────────────────────────────────────────

func TestPenaltyForSkill_BonusIsZero(t *testing.T) {
	s := MissingSkill{Skill: "Ansible", Severity: "blocker", RequirementType: "bonus"}
	if penaltyForSkill(s) != 0 {
		t.Error("bonus requirement type should always return 0 penalty")
	}
}

func TestPenaltyForSkill_HardBlocker(t *testing.T) {
	s := MissingSkill{Skill: "Clearance", Severity: "blocker", RequirementType: "hard"}
	if penaltyForSkill(s) != 2 {
		t.Errorf("expected 2 for blocker, got %d", penaltyForSkill(s))
	}
}

func TestPenaltyForSkill_PreferredMajor(t *testing.T) {
	s := MissingSkill{Skill: "AWS", Severity: "major", RequirementType: "preferred"}
	if penaltyForSkill(s) != 1 {
		t.Errorf("expected 1 for major, got %d", penaltyForSkill(s))
	}
}

func TestParseLLMResponse_RequirementTypePopulated(t *testing.T) {
	raw := `{"score":3,"matched_skills":[],"missing_skills":[{"skill":"AWS","severity":"major","requirement_type":"hard"}],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.MissingSkills[0].RequirementType != "hard" {
		t.Errorf("expected requirement_type 'hard', got %q", a.MissingSkills[0].RequirementType)
	}
}

func TestParseLLMResponse_RequirementTypeDefaultsToPreferred(t *testing.T) {
	raw := `{"score":3,"matched_skills":[],"missing_skills":[{"skill":"Terraform","severity":"minor"}],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.MissingSkills[0].RequirementType != "preferred" {
		t.Errorf("expected default 'preferred', got %q", a.MissingSkills[0].RequirementType)
	}
}

// ── Task 1.4 — Evidence-Based Matching (Snippets) ─────────────────────────────

func TestParseLLMResponse_MatchedSkillsV2Structure(t *testing.T) {
	raw := `{"score":4,"matched_skills":[{"skill":"Go","match_type":"exact","jd_snippet":"5+ years Go experience","resume_snippet":"Built microservices in Go"}],"missing_skills":[],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.MatchedSkills) != 1 {
		t.Fatalf("expected 1 matched skill, got %d", len(a.MatchedSkills))
	}
	ms := a.MatchedSkills[0]
	if ms.Skill != "Go" {
		t.Errorf("expected skill 'Go', got %q", ms.Skill)
	}
	if ms.MatchType != "exact" {
		t.Errorf("expected match_type 'exact', got %q", ms.MatchType)
	}
	if ms.JDSnippet != "5+ years Go experience" {
		t.Errorf("expected jd_snippet, got %q", ms.JDSnippet)
	}
	if ms.ResumeSnippet != "Built microservices in Go" {
		t.Errorf("expected resume_snippet, got %q", ms.ResumeSnippet)
	}
}

func TestParseLLMResponse_MissingSkillsV2Structure(t *testing.T) {
	raw := `{"score":3,"matched_skills":[],"missing_skills":[{"skill":"Kubernetes","severity":"major","requirement_type":"preferred","jd_snippet":"Kubernetes orchestration preferred"}],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.MissingSkills) != 1 {
		t.Fatalf("expected 1 missing skill, got %d", len(a.MissingSkills))
	}
	ms := a.MissingSkills[0]
	if ms.JDSnippet != "Kubernetes orchestration preferred" {
		t.Errorf("expected jd_snippet, got %q", ms.JDSnippet)
	}
}

func TestParseLLMResponse_FallsBackToV1OnFlatMatchedSkills(t *testing.T) {
	raw := `{"score":3,"matched_skills":["Python","Docker"],"missing_skills":[],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.MatchedSkills) != 2 {
		t.Fatalf("expected 2 matched skills from v1 fallback, got %d", len(a.MatchedSkills))
	}
	if a.MatchedSkills[0].Skill != "Python" {
		t.Errorf("expected 'Python', got %q", a.MatchedSkills[0].Skill)
	}
	if a.MatchedSkills[0].MatchType != "exact" {
		t.Errorf("v1 fallback should default to match_type 'exact', got %q", a.MatchedSkills[0].MatchType)
	}
}

func TestParseLLMResponse_EmptySnippetIsHandled(t *testing.T) {
	raw := `{"score":4,"matched_skills":[{"skill":"React","match_type":"inferred"}],"missing_skills":[],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.MatchedSkills[0].JDSnippet != "" {
		t.Error("expected empty jd_snippet for inferred match")
	}
}

// ── Task 2.2 — Cluster Penalty Caps ───────────────────────────────────────────

func TestComputeAdjustedScore_CloudClusterCapped(t *testing.T) {
	// AWS, Lambda, S3 are all "cloud" — cluster penalty should be capped at 1
	missing := []MissingSkill{
		{Skill: "AWS", Severity: "major", RequirementType: "preferred", ClusterGroup: "cloud"},
		{Skill: "Lambda", Severity: "major", RequirementType: "preferred", ClusterGroup: "cloud"},
		{Skill: "S3", Severity: "major", RequirementType: "preferred", ClusterGroup: "cloud"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	cloudPenalty := breakdown.Clusters["cloud"]
	if cloudPenalty > 1 {
		t.Errorf("cloud cluster penalty should be capped at 1, got %d", cloudPenalty)
	}
}

func TestComputeAdjustedScore_SecurityClusterHigherCap(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "Splunk", Severity: "blocker", RequirementType: "hard", ClusterGroup: "security"},
		{Skill: "Clearance", Severity: "blocker", RequirementType: "hard", ClusterGroup: "security"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	secPenalty := breakdown.Clusters["security"]
	if secPenalty > 2 {
		t.Errorf("security cluster penalty should be capped at 2, got %d", secPenalty)
	}
}

func TestComputeAdjustedScore_MultipleClustersCombine(t *testing.T) {
	missing := []MissingSkill{
		{Skill: "AWS", Severity: "major", RequirementType: "preferred", ClusterGroup: "cloud"},
		{Skill: "Docker", Severity: "major", RequirementType: "preferred", ClusterGroup: "devops"},
	}
	_, breakdown := computeAdjustedScore(5, missing)
	// Each cluster contributes up to 1, so total cluster penalty = 2
	if breakdown.TotalPenalty < 2 {
		t.Errorf("expected at least 2 total from two clusters, got %d", breakdown.TotalPenalty)
	}
}

func TestClusterPenaltyCap_KnownGroups(t *testing.T) {
	if clusterPenaltyCap("security") != 2 {
		t.Error("security cap should be 2")
	}
	if clusterPenaltyCap("cloud") != 1 {
		t.Error("cloud cap should be 1")
	}
}

func TestClusterPenaltyCap_DefaultCap(t *testing.T) {
	if clusterPenaltyCap("other") != 1 {
		t.Error("default cap should be 1")
	}
	if clusterPenaltyCap("frontend") != 1 {
		t.Error("frontend cap should be 1")
	}
}

// ── Task 2.3 — LLM Output Validation ──────────────────────────────────────────

func TestValidateLLMOutput_ValidResult(t *testing.T) {
	a := Analysis{
		Score:         4,
		MatchedSkills: []MatchedSkill{{Skill: "Go"}},
		MissingSkills: []MissingSkill{{Skill: "AWS", Severity: "major"}},
		Reasoning:     "Good match.",
	}
	r := validateLLMOutput(a, "long jd "+strings.Repeat("x", 500), "resume")
	if !r.Valid {
		t.Errorf("expected valid, got errors: %v", r.Errors)
	}
}

func TestValidateLLMOutput_ScoreOutOfRange(t *testing.T) {
	a := Analysis{Score: 9, Reasoning: "ok"}
	r := validateLLMOutput(a, "", "")
	if r.Valid {
		t.Error("expected invalid for score 9")
	}
}

func TestValidateLLMOutput_SkillInBothMatchedAndMissing(t *testing.T) {
	a := Analysis{
		Score:         3,
		MatchedSkills: []MatchedSkill{{Skill: "AWS"}},
		MissingSkills: []MissingSkill{{Skill: "AWS", Severity: "major"}},
		Reasoning:     "ok",
	}
	r := validateLLMOutput(a, "", "")
	if r.Valid {
		t.Error("expected invalid when skill in both matched and missing")
	}
}

func TestValidateLLMOutput_InvalidSeverity(t *testing.T) {
	// "critical" is now normalized to "blocker" in parseLLMResponse before
	// validation runs — validateLLMOutput only sees valid values.
	// This test verifies normalization works correctly instead.
	if got := normalizeSeverity("critical"); got != "blocker" {
		t.Errorf("normalizeSeverity(\"critical\") = %q, want \"blocker\"", got)
	}
	if got := normalizeSeverity("high"); got != "major" {
		t.Errorf("normalizeSeverity(\"high\") = %q, want \"major\"", got)
	}
	if got := normalizeSeverity("low"); got != "minor" {
		t.Errorf("normalizeSeverity(\"low\") = %q, want \"minor\"", got)
	}
}

func TestValidateLLMOutput_EmptyReasoning(t *testing.T) {
	a := Analysis{Score: 3, Reasoning: "   "}
	r := validateLLMOutput(a, "", "")
	if r.Valid {
		t.Error("expected invalid for empty reasoning")
	}
}

func TestValidateLLMOutput_NoMatchedSkillsOnRichJD(t *testing.T) {
	a := Analysis{
		Score:     3,
		Reasoning: "ok",
	}
	r := validateLLMOutput(a, strings.Repeat("x", 600), "resume")
	if r.Valid {
		t.Error("expected invalid: no matched skills for rich JD")
	}
}

func TestPartialFallbackAnalysis_ReturnsValidStruct(t *testing.T) {
	fb := partialFallbackAnalysis()
	if fb.Score < 1 || fb.Score > 5 {
		t.Errorf("fallback score must be 1-5, got %d", fb.Score)
	}
	if fb.Reasoning == "" {
		t.Error("fallback reasoning should not be empty")
	}
}

// ── Task 3.1 — Resume Suggestions ─────────────────────────────────────────────

func TestParseLLMResponse_SuggestionsPopulated(t *testing.T) {
	raw := `{"score":3,"matched_skills":[],"missing_skills":[],"reasoning":"ok","suggestions":[{"title":"Clarify AWS","detail":"Add specifics about S3 and EC2.","job_requirement":"AWS required"}]}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.Suggestions) != 1 {
		t.Fatalf("expected 1 suggestion, got %d", len(a.Suggestions))
	}
	if a.Suggestions[0].Title != "Clarify AWS" {
		t.Errorf("expected title 'Clarify AWS', got %q", a.Suggestions[0].Title)
	}
}

func TestParseLLMResponse_SuggestionsEmptyIsValid(t *testing.T) {
	raw := `{"score":4,"matched_skills":[],"missing_skills":[],"reasoning":"ok"}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.Suggestions) != 0 {
		t.Errorf("expected empty suggestions, got %d", len(a.Suggestions))
	}
}

func TestParseLLMResponse_SuggestionsMaxThree(t *testing.T) {
	suggestions := `[
		{"title":"A","detail":"d","job_requirement":"r"},
		{"title":"B","detail":"d","job_requirement":"r"},
		{"title":"C","detail":"d","job_requirement":"r"},
		{"title":"D","detail":"d","job_requirement":"r"}
	]`
	raw := `{"score":3,"matched_skills":[],"missing_skills":[],"reasoning":"ok","suggestions":` + suggestions + `}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(a.Suggestions) > 3 {
		t.Errorf("suggestions should be capped at 3, got %d", len(a.Suggestions))
	}
}

// ── Additional edge cases ─────────────────────────────────────────────────────

func TestParseLLMResponse_EmptySkillLists(t *testing.T) {
	raw := `{"score": 3, "matched_skills": [], "missing_skills": [], "reasoning": "No skills detected."}`
	a, err := parseLLMResponse(raw, "", modeConfigs["detailed"])
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Score != 3 {
		t.Errorf("expected score 3, got %d", a.Score)
	}
	if len(a.MatchedSkills) != 0 {
		t.Errorf("expected 0 matched skills, got %d", len(a.MatchedSkills))
	}
	if len(a.MissingSkills) != 0 {
		t.Errorf("expected 0 missing skills, got %d", len(a.MissingSkills))
	}
}

func TestComputeAdjustedScore_MinorCapAt1(t *testing.T) {
	// 5 minors should cap total minor penalty at -1, not -2
	missing := []MissingSkill{
		{Skill: "Skill A", Severity: "minor"},
		{Skill: "Skill B", Severity: "minor"},
		{Skill: "Skill C", Severity: "minor"},
		{Skill: "Skill D", Severity: "minor"},
		{Skill: "Skill E", Severity: "minor"},
	}
	adjusted, pb := computeAdjustedScore(4, missing)
	if pb.MinorPenalty > 1 {
		t.Errorf("minor penalty should be capped at 1, got %d", pb.MinorPenalty)
	}
	if adjusted < 3 {
		t.Errorf("5 minors from score 4 should not drop below 3, got %d", adjusted)
	}
}

func TestComputeAdjustedScore_NeverBelowOneWithManyBlockers(t *testing.T) {
	// Many blockers should not push score below 1
	missing := []MissingSkill{
		{Skill: "TS/SCI Clearance", Severity: "blocker"},
		{Skill: "US Citizenship", Severity: "blocker"},
		{Skill: "Polygraph", Severity: "blocker"},
		{Skill: "Secret Clearance", Severity: "blocker"},
	}
	adjusted, _ := computeAdjustedScore(2, missing)
	if adjusted < 1 {
		t.Errorf("adjusted score should never go below 1, got %d", adjusted)
	}
}

func TestKeywordBoost_MultipleClearanceLevels(t *testing.T) {
	jd := "Must have TS/SCI clearance with full scope polygraph"
	skills := []MissingSkill{
		{Skill: "TS/SCI", Severity: "major"},
		{Skill: "Polygraph", Severity: "major"},
	}
	results := keywordBoost(skills, jd)
	for _, result := range results {
		if result.Severity != "blocker" {
			t.Errorf("expected %q to be upgraded to blocker in clearance JD, got %q",
				result.Skill, result.Severity)
		}
	}
}

func TestKeywordBoost_PreservesMinorSeverity(t *testing.T) {
	// A minor skill with no clearance/years keywords should stay minor
	skills := []MissingSkill{
		{Skill: "Tailwind CSS", Severity: "minor"},
	}
	results := keywordBoost(skills, "Looking for a full stack developer with React experience")
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Severity != "minor" {
		t.Errorf("expected 'minor' to be preserved, got %q", results[0].Severity)
	}
}

// ── Salary provider dispatch ──────────────────────────────────────────────────

func TestCallSalaryLLM_UnknownProviderReturnsError(t *testing.T) {
	cfg := config.Defaults()
	_, _, err := callSalaryLLM("prompt", "unknown_provider", 0.2, cfg)
	if err == nil {
		t.Fatal("expected error for unknown provider, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported provider") {
		t.Errorf("expected 'unsupported provider' in error, got: %v", err)
	}
}

func TestCallSalaryLLM_OpenAIMissingKeyReturnsError(t *testing.T) {
	cfg := config.Defaults()
	cfg.OpenAIAPIKey = ""
	_, _, err := callSalaryLLM("prompt", "openai", 0.2, cfg)
	if err == nil {
		t.Fatal("expected error for missing OpenAI key, got nil")
	}
	if !strings.Contains(err.Error(), "OpenAI API key") {
		t.Errorf("expected key error, got: %v", err)
	}
}

func TestCallSalaryLLM_GeminiMissingKeyReturnsError(t *testing.T) {
	cfg := config.Defaults()
	cfg.GeminiAPIKey = ""
	_, _, err := callSalaryLLM("prompt", "gemini", 0.2, cfg)
	if err == nil {
		t.Fatal("expected error for missing Gemini key, got nil")
	}
	if !strings.Contains(err.Error(), "Gemini API key") {
		t.Errorf("expected key error, got: %v", err)
	}
}

func TestCallSalaryLLM_AnthropicMissingKeyReturnsError(t *testing.T) {
	cfg := config.Defaults()
	cfg.AnthropicAPIKey = ""
	_, _, err := callSalaryLLM("prompt", "anthropic", 0.2, cfg)
	if err == nil {
		t.Fatal("expected error for missing Anthropic key, got nil")
	}
}

// ── isThinkingModel ───────────────────────────────────────────────────────────

func TestIsThinkingModel_Gemma4E4b(t *testing.T) {
	if !isThinkingModel("gemma4:e4b") {
		t.Error("gemma4:e4b should be a thinking model")
	}
}

func TestIsThinkingModel_Gemma4E2b(t *testing.T) {
	if !isThinkingModel("gemma4:e2b") {
		t.Error("gemma4:e2b should be a thinking model")
	}
}

func TestIsThinkingModel_DeepSeekR1(t *testing.T) {
	if !isThinkingModel("deepseek-r1:7b") {
		t.Error("deepseek-r1:7b should be a thinking model")
	}
}

func TestIsThinkingModel_QwQ(t *testing.T) {
	if !isThinkingModel("qwq:32b") {
		t.Error("qwq:32b should be a thinking model")
	}
}

func TestIsThinkingModel_PrefixMatch(t *testing.T) {
	if !isThinkingModel("gemma4:latest") {
		t.Error("gemma4:latest should match via prefix")
	}
}

func TestIsThinkingModel_Llama31NotThinking(t *testing.T) {
	if isThinkingModel("llama3.1:8b") {
		t.Error("llama3.1:8b should NOT be a thinking model")
	}
}

func TestIsThinkingModel_Gemma3NotThinking(t *testing.T) {
	if isThinkingModel("gemma3:12b") {
		t.Error("gemma3:12b should NOT be a thinking model")
	}
}

func TestIsThinkingModel_EmptyString(t *testing.T) {
	if isThinkingModel("") {
		t.Error("empty string should NOT be a thinking model")
	}
}

func TestIsThinkingModel_UnknownModel(t *testing.T) {
	if isThinkingModel("unknownmodel:7b") {
		t.Error("unknown model should NOT be a thinking model")
	}
}

// ── stripThinking ─────────────────────────────────────────────────────────────

func TestStripThinking_RemovesThinkTags(t *testing.T) {
	input := "<think>some reasoning here</think>\n{\"score\": 4}"
	result := stripThinking(input)
	if result != `{"score": 4}` {
		t.Errorf("expected JSON only, got %q", result)
	}
}

func TestStripThinking_RemovesThinkingProcessPreamble(t *testing.T) {
	input := "Thinking Process:\n1. Analyze\n2. Evaluate\n{\"score\": 4}"
	result := stripThinking(input)
	if result != `{"score": 4}` {
		t.Errorf("expected JSON only, got %q", result)
	}
}

func TestStripThinking_PassthroughCleanJSON(t *testing.T) {
	input := `{"score": 4, "reasoning": "Good match."}`
	result := stripThinking(input)
	if result != input {
		t.Errorf("clean JSON should pass through unchanged, got %q", result)
	}
}

func TestStripThinking_EmptyString(t *testing.T) {
	if stripThinking("") != "" {
		t.Error("empty string should return empty string")
	}
}

// ── modeConfigs thinking entries ────────────────────────────────────────────

func TestModeConfigs_ThinkingEntriesPresent(t *testing.T) {
	for _, mode := range []string{"fast_thinking", "standard_thinking", "detailed_thinking"} {
		if _, ok := modeConfigs[mode]; !ok {
			t.Errorf("modeConfigs missing entry: %q", mode)
		}
	}
}

func TestModeConfigs_ThinkingSnippetLenFixed(t *testing.T) {
	for _, mode := range []string{"fast_thinking", "standard_thinking", "detailed_thinking"} {
		if modeConfigs[mode].SnippetLen != 60 {
			t.Errorf("%s SnippetLen = %d, want 60", mode, modeConfigs[mode].SnippetLen)
		}
	}
}

func TestModeConfigs_ThinkingMaxMatchedFixed(t *testing.T) {
	for _, mode := range []string{"fast_thinking", "standard_thinking", "detailed_thinking"} {
		if modeConfigs[mode].MaxMatched != 10 {
			t.Errorf("%s MaxMatched = %d, want 10", mode, modeConfigs[mode].MaxMatched)
		}
	}
}

func TestModeConfigs_ThinkingMaxMissingFixed(t *testing.T) {
	for _, mode := range []string{"fast_thinking", "standard_thinking", "detailed_thinking"} {
		if modeConfigs[mode].MaxMissing != 7 {
			t.Errorf("%s MaxMissing = %d, want 7", mode, modeConfigs[mode].MaxMissing)
		}
	}
}

func TestModeConfigs_ThinkingMaxTokensDoubled(t *testing.T) {
	if modeConfigs["fast_thinking"].MaxTokens != 1600 {
		t.Errorf("fast_thinking MaxTokens = %d, want 1600", modeConfigs["fast_thinking"].MaxTokens)
	}
	if modeConfigs["standard_thinking"].MaxTokens != 3600 {
		t.Errorf("standard_thinking MaxTokens = %d, want 3600", modeConfigs["standard_thinking"].MaxTokens)
	}
	if modeConfigs["detailed_thinking"].MaxTokens != 8192 {
		t.Errorf("detailed_thinking MaxTokens = %d, want 8192", modeConfigs["detailed_thinking"].MaxTokens)
	}
}

func TestModeConfigs_ThinkingSuggestionsFollowBaseMode(t *testing.T) {
	if modeConfigs["fast_thinking"].Suggestions {
		t.Error("fast_thinking Suggestions should be false")
	}
	if modeConfigs["standard_thinking"].Suggestions {
		t.Error("standard_thinking Suggestions should be false")
	}
	if !modeConfigs["detailed_thinking"].Suggestions {
		t.Error("detailed_thinking Suggestions should be true")
	}
}

// ── modelMaxMode parity with Python MODEL_MAX_MODE ──────────────────────────

func TestGetModelMaxMode_UnknownDefaultsToStandard(t *testing.T) {
	if got := getModelMaxMode("totally-unknown-model:99b"); got != "standard" {
		t.Errorf("unknown model = %q, want standard (Python parity)", got)
	}
}

func TestGetModelMaxMode_MistralLatestIsStandard(t *testing.T) {
	if got := getModelMaxMode("mistral:latest"); got != "standard" {
		t.Errorf("mistral:latest = %q, want standard", got)
	}
}

func TestGetModelMaxMode_Phi35MatchesPython(t *testing.T) {
	if got := getModelMaxMode("phi3.5:3.8b"); got != "detailed" {
		t.Errorf("phi3.5:3.8b = %q, want detailed (Python parity)", got)
	}
}

func TestGetModelMaxMode_TagVariantResolvesViaBaseName(t *testing.T) {
	// Python matches on the base name before ":" — an unknown tag of a
	// known family resolves through that family's entries.
	if got := getModelMaxMode("llama3.1:8b-instruct"); got != "detailed" {
		t.Errorf("llama3.1:8b-instruct = %q, want detailed", got)
	}
	if got := getModelMaxMode("gemma3:1b"); got != "fast" {
		t.Errorf("gemma3:1b = %q, want fast (exact match)", got)
	}
}

func TestGetModelMaxMode_QwenCoderIsDetailed(t *testing.T) {
	if got := getModelMaxMode("qwen2.5-coder:32b"); got != "detailed" {
		t.Errorf("qwen2.5-coder:32b = %q, want detailed", got)
	}
}
