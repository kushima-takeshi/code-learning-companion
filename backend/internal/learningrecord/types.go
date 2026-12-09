package learningrecord

import "time"

type SaveInput struct {
	RequestID  string     `json:"request_id"`
	Theme      string     `json:"theme"`
	Repository string     `json:"repository,omitempty"`
	Questions  []Question `json:"questions"`
}

type Question struct {
	Type     string   `json:"type"`
	Prompt   string   `json:"prompt"`
	Answer   Answer   `json:"answer"`
	Feedback Feedback `json:"feedback"`
}

type Answer struct {
	Text     string `json:"text"`
	HintUsed *bool  `json:"hint_used"`
	// Code is the learner's submitted answer code. Empty means it was omitted.
	// Repository source is not stored in this field.
	Code string `json:"code,omitempty"`
}

type Feedback struct {
	Understanding string `json:"understanding"`
	Explanation   string `json:"explanation"`
}

type Record struct {
	ID         string
	UserID     string
	RequestID  string
	Theme      string
	Repository string
	Questions  []Question
	CreatedAt  time.Time
}

// RecordSummary omits answers, feedback and internal ownership information.
type RecordSummary struct {
	ID          string    `json:"id"`
	Theme       string    `json:"theme"`
	Repository  string    `json:"repository,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	ReviewEnded bool      `json:"review_ended,omitempty"`
}

type ListPage struct {
	Records []RecordSummary `json:"records"`
	HasMore bool            `json:"has_more"`
}
