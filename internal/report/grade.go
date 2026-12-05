package report

import (
	"math"
	"slices"
	"strings"
)

const InsufficientEvidence = "insufficient_evidence"

const NoGrade = "n/a"

type Rubric struct {
	Name   string
	Weight float64
	Labels []LabelScore
}

type LabelScore struct {
	Label string
	Score float64
}

// docs/sessions.md#checkup-report
var Rubrics = []Rubric{
	{"efficiency", 0.30, []LabelScore{{"efficient", 1}, {"minor_detours", 0.67}, {"major_detours", 0.33}, {"unproductive", 0}}},
	{"code_quality", 0.25, []LabelScore{{"sound", 1}, {"minor_issues", 0.5}, {"unsound", 0}}},
	{"procedure_compliance", 0.25, []LabelScore{{"followed", 1}, {"minor_lapse", 0.5}, {"breached", 0}}},
	{"verbosity", 0.20, []LabelScore{{"proportionate", 1}, {"uneven", 0.5}, {"disproportionate", 0}}},
}

var letters = []struct {
	min    float64
	letter string
}{{0.90, "A"}, {0.80, "B"}, {0.70, "C"}, {0.60, "D"}}

type Scores struct {
	Grade        string        `json:"grade"`
	Score        *float64      `json:"score"`
	Rubrics      []RubricScore `json:"rubrics"`
	Coverage     Coverage      `json:"coverage"`
	UsedSkills   []UsedSkill   `json:"used_skills"`
	UnusedSkills []string      `json:"unused_skills"`
}

type RubricScore struct {
	Name         string         `json:"name"`
	Weight       float64        `json:"weight"`
	Score        *float64       `json:"score"`
	Judged       int            `json:"judged"`
	Insufficient int            `json:"insufficient"`
	Labels       map[string]int `json:"labels"`
}

type Coverage struct {
	WithSkills int      `json:"with_skills"`
	Sessions   int      `json:"sessions"`
	Ratio      *float64 `json:"ratio"`
}

func Grade(r Report) Scores {
	out := Scores{Rubrics: make([]RubricScore, 0, len(Rubrics)), UsedSkills: []UsedSkill{}, UnusedSkills: []string{}}
	means := make([]float64, len(Rubrics))
	total := 0.0
	for i, rb := range Rubrics {
		rs := RubricScore{Name: rb.Name, Labels: map[string]int{}}
		sum := 0.0
		for _, s := range r.Sessions {
			l := labelOf(s.Labels, rb.Name)
			rs.Labels[l]++
			if l == InsufficientEvidence {
				rs.Insufficient++

				continue
			}
			for _, ls := range rb.Labels {
				if ls.Label == l {
					sum += ls.Score
				}
			}
			rs.Judged++
		}
		if rs.Judged > 0 {
			means[i] = sum / float64(rs.Judged)
			rs.Score = ptr(round4(means[i]))
			total += rb.Weight
		}
		out.Rubrics = append(out.Rubrics, rs)
	}
	if total > 0 {
		score := 0.0
		for i, rb := range Rubrics {
			if out.Rubrics[i].Score == nil {
				continue
			}
			w := rb.Weight / total
			out.Rubrics[i].Weight = w
			score += w * means[i]
		}
		// docs/implementation-rules/internal-report.md#letter-thresholds
		score = round4(score)
		out.Score = &score
		out.Grade = "F"
		for _, l := range letters {
			if score >= l.min {
				out.Grade = l.letter

				break
			}
		}
	} else {
		out.Grade = NoGrade
	}

	used := skillUses(r.Sessions)
	for _, s := range r.Sessions {
		if len(s.SkillsUsed) > 0 {
			out.Coverage.WithSkills++
		}
	}
	for n, c := range used {
		out.UsedSkills = append(out.UsedSkills, UsedSkill{Name: n, Sessions: Count(c)})
	}
	slices.SortFunc(out.UsedSkills, func(a, b UsedSkill) int { return strings.Compare(a.Name, b.Name) })
	out.Coverage.Sessions = len(r.Sessions)
	if out.Coverage.Sessions > 0 {
		out.Coverage.Ratio = ptr(round4(float64(out.Coverage.WithSkills) / float64(out.Coverage.Sessions)))
	}
	for _, f := range r.Skills.Found {
		if used[f.Name] == 0 && !slices.Contains(out.UnusedSkills, f.Name) {
			out.UnusedSkills = append(out.UnusedSkills, f.Name)
		}
	}
	slices.Sort(out.UnusedSkills)

	return out
}

func labelOf(l Labels, rubric string) string {
	switch rubric {
	case "efficiency":
		return l.Efficiency.Label
	case "code_quality":
		return l.CodeQuality.Label
	case "procedure_compliance":
		return l.ProcedureCompliance.Label
	case "verbosity":
		return l.Verbosity.Label
	}

	return ""
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func ptr(v float64) *float64 { return &v }
