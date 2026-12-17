package ispring

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseDetailedResultsReadsOfficialQuizReportSummaryAndQuestionAnswers(t *testing.T) {
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<quizReport xmlns="http://www.ispringsolutions.com/ispring/quizbuilder/quizresults" version="9">
  <quizSettings>
    <passingPercent>70</passingPercent>
  </quizSettings>
  <summary passed="true" percent="85" finishTimestamp="2026-05-25T09:00:00Z" />
  <questions>
    <multipleChoiceQuestion id="q1" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
      <direction><text>Ibukota Indonesia?</text></direction>
      <answers correctAnswerIndex="1" userAnswerIndex="1">
        <answer><text>Bandung</text></answer>
        <answer><text>Jakarta</text></answer>
      </answers>
    </multipleChoiceQuestion>
    <essayQuestion id="q2" evaluationEnabled="false" maxPoints="20" awardedPoints="0" status="answered">
      <direction><text>Jelaskan makna gotong royong.</text></direction>
      <userAnswer>Gotong royong adalah kerja bersama untuk kepentingan bersama.</userAnswer>
    </essayQuestion>
  </questions>
  <groups />
</quizReport>`

	report, err := ParseDetailedResults(xml)
	if err != nil {
		t.Fatalf("ParseDetailedResults returned error: %v", err)
	}

	if report.Version != "9" {
		t.Fatalf("expected version 9, got %q", report.Version)
	}
	if report.Summary == nil {
		t.Fatalf("expected summary to be parsed")
	}
	if !report.Summary.Passed || report.Summary.Percent != 85 || report.Summary.FinishTimestamp != "2026-05-25T09:00:00Z" {
		t.Fatalf("summary mismatch: %+v", report.Summary)
	}
	if len(report.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(report.Questions))
	}

	mc := report.Questions[0]
	if mc.ID != "q1" || mc.Type != "multipleChoiceQuestion" || mc.Text != "Ibukota Indonesia?" {
		t.Fatalf("multiple choice identity mismatch: %+v", mc)
	}
	if mc.UserAnswer != "Jakarta" || mc.CorrectAnswer != "Jakarta" {
		t.Fatalf("multiple choice answers mismatch: user=%q correct=%q", mc.UserAnswer, mc.CorrectAnswer)
	}
	if !mc.EvaluationEnabled || mc.Status != "correct" || mc.AwardedPoints != 10 || mc.MaxPoints != 10 {
		t.Fatalf("multiple choice scoring mismatch: %+v", mc)
	}

	essay := report.Questions[1]
	if essay.ID != "q2" || essay.Type != "essayQuestion" {
		t.Fatalf("essay identity mismatch: %+v", essay)
	}
	if essay.EvaluationEnabled {
		t.Fatalf("essay should not be evaluation-enabled: %+v", essay)
	}
	if essay.UserAnswer != "Gotong royong adalah kerja bersama untuk kepentingan bersama." {
		t.Fatalf("essay user answer mismatch: %q", essay.UserAnswer)
	}
	if essay.CorrectAnswer != "Perlu Penilaian Manual" {
		t.Fatalf("essay correct answer mismatch: %q", essay.CorrectAnswer)
	}
}

func TestParseDetailedResultsHandlesRichISpringQuestionTypes(t *testing.T) {
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<quizReport version="9">
  <quizSettings><passingPercent>70</passingPercent></quizSettings>
  <summary passed="false" percent="50" />
  <questions>
    <multipleResponseQuestion id="mr" evaluationEnabled="true" maxPoints="10" awardedPoints="5" status="partially">
      <direction><text>Pilih bilangan genap.</text></direction>
      <answers>
        <answer correct="true" selected="true"><text>2</text></answer>
        <answer correct="true" selected="false"><text>4</text></answer>
        <answer correct="false" selected="true"><text>5</text></answer>
      </answers>
    </multipleResponseQuestion>
    <matchingQuestion id="match" evaluationEnabled="true" maxPoints="10" awardedPoints="10" status="correct">
      <direction><text>Pasangkan negara dan ibu kota.</text></direction>
      <premises><premise>Indonesia</premise><premise>Jepang</premise></premises>
      <responses><response>Jakarta</response><response>Tokyo</response></responses>
      <matches><match premiseIndex="0" responseIndex="0" /><match premiseIndex="1" responseIndex="1" /></matches>
      <userAnswer><match premiseIndex="0" responseIndex="0" /><match premiseIndex="1" responseIndex="1" /></userAnswer>
    </matchingQuestion>
    <sequenceQuestion id="seq" evaluationEnabled="true" maxPoints="10" awardedPoints="0" status="incorrect">
      <direction><text>Urutkan angka.</text></direction>
      <answers>
        <answer originalIndex="1" userDefinedPosition="0">Dua</answer>
        <answer originalIndex="0" userDefinedPosition="1">Satu</answer>
      </answers>
    </sequenceQuestion>
    <typeInQuestion id="typein" evaluationEnabled="true" maxPoints="5" awardedPoints="5" status="correct" userAnswer="merdeka">
      <direction><text>Kata kunci proklamasi.</text></direction>
      <acceptableAnswers><answer>merdeka</answer><answer>kemerdekaan</answer></acceptableAnswers>
    </typeInQuestion>
    <fillInTheBlankQuestionEx id="fib" evaluationEnabled="true" maxPoints="5" awardedPoints="5" status="correct">
      <direction><text>Lengkapi kalimat.</text></direction>
      <details>
        <blank userAnswer="air"><answer>air</answer><answer>H2O</answer></blank>
        <blank userAnswer=""><answer>oksigen</answer></blank>
      </details>
    </fillInTheBlankQuestionEx>
  </questions>
  <groups />
</quizReport>`

	report, err := ParseDetailedResults(xml)
	if err != nil {
		t.Fatalf("ParseDetailedResults returned error: %v", err)
	}
	if len(report.Questions) != 5 {
		t.Fatalf("expected 5 questions, got %d", len(report.Questions))
	}

	assertQuestion := func(index int, userAnswer string, correctAnswer string) {
		t.Helper()
		q := report.Questions[index]
		if q.UserAnswer != userAnswer || q.CorrectAnswer != correctAnswer {
			t.Fatalf("%s answers mismatch: user=%q correct=%q", q.ID, q.UserAnswer, q.CorrectAnswer)
		}
	}

	assertQuestion(0, "2; 5", "2; 4")
	assertQuestion(1, "Indonesia - Jakarta; Jepang - Tokyo", "Indonesia - Jakarta; Jepang - Tokyo")
	assertQuestion(2, "1. Dua; 2. Satu", "1. Satu; 2. Dua")
	assertQuestion(3, "merdeka", "merdeka; kemerdekaan")
	assertQuestion(4, "air; ______", "air, H2O; oksigen")

	// Structured fields for server-side grading (audit C1, D2).
	if got := report.Questions[0].UserChoices; strings.Join(got, "|") != "2|5" {
		t.Fatalf("MR UserChoices = %v", got)
	}
	if got := report.Questions[1].UserPairs; len(got) != 2 || got[0] != [2]string{"Indonesia", "Jakarta"} || got[1] != [2]string{"Jepang", "Tokyo"} {
		t.Fatalf("matching UserPairs = %v", got)
	}
	if got := report.Questions[2].UserOrder; strings.Join(got, "|") != "Dua|Satu" {
		t.Fatalf("sequence UserOrder = %v", got)
	}
	if report.Questions[3].UserChoices != nil || report.Questions[3].UserPairs != nil || report.Questions[3].UserOrder != nil {
		t.Fatalf("type-in question must not carry structured answers")
	}
}

func TestParseDetailedResultsStructuredChoiceForMultipleChoice(t *testing.T) {
	xml := `<quizReport version="9"><questions>
    <multipleChoiceQuestion id="mc" maxPoints="5" awardedPoints="0" status="incorrect">
      <direction><text>Pilih.</text></direction>
      <answers correctAnswerIndex="0" userAnswerIndex="1"><answer><text>A</text></answer><answer><text>B</text></answer></answers>
    </multipleChoiceQuestion>
    <trueFalseQuestion id="tf" maxPoints="5" awardedPoints="0" status="incorrect">
      <direction><text>Benar?</text></direction>
      <answers correctAnswerIndex="0"><answer><text>True</text></answer><answer><text>False</text></answer></answers>
    </trueFalseQuestion>
  </questions></quizReport>`
	report, err := ParseDetailedResults(xml)
	if err != nil {
		t.Fatalf("ParseDetailedResults returned error: %v", err)
	}
	if got := report.Questions[0].UserChoices; len(got) != 1 || got[0] != "B" {
		t.Fatalf("MC UserChoices = %v", got)
	}
	if got := report.Questions[1].UserChoices; got != nil {
		t.Fatalf("unanswered TF UserChoices = %v, want nil", got)
	}
}

func TestParseDetailedResultsUsesISpringDefaultEvaluationWhenAttributeIsMissing(t *testing.T) {
	xml := `<quizReport version="8">
  <questions>
    <multipleChoiceQuestion id="graded" maxPoints="1" awardedPoints="1" status="correct">
      <direction><text>Graded by default?</text></direction>
      <answers correctAnswerIndex="0" userAnswerIndex="0"><answer><text>Yes</text></answer></answers>
    </multipleChoiceQuestion>
    <essayQuestion id="essay" maxPoints="1" awardedPoints="0" status="answered">
      <direction><text>Essay?</text></direction>
      <userAnswer>Text</userAnswer>
    </essayQuestion>
  </questions>
</quizReport>`

	report, err := ParseDetailedResults(xml)
	if err != nil {
		t.Fatalf("ParseDetailedResults returned error: %v", err)
	}
	if len(report.Questions) != 2 {
		t.Fatalf("expected 2 questions, got %d", len(report.Questions))
	}
	if !report.Questions[0].EvaluationEnabled {
		t.Fatalf("multipleChoiceQuestion should be graded by default")
	}
	if report.Questions[1].EvaluationEnabled {
		t.Fatalf("essayQuestion should not be graded by default")
	}
}

func TestParseDetailedResultsHandlesSyntheticV2Report(t *testing.T) {
	// 14 of 64 correct rounds to 21.9%. Generate the report in memory so
	// regression tests never require school content or a captured submission.
	const total = 64
	var xml strings.Builder
	xml.WriteString(`<quizReport xmlns="http://www.ispringsolutions.com/ispring/quizbuilder/quizresults" version="2">
		<quizSettings><passingPercent>25</passingPercent></quizSettings>
		<summary passed="false" percent="21.9" />
		<questions>`)
	for i := 1; i <= total; i++ {
		status, points := "incorrect", 0
		if i <= 14 {
			status, points = "correct", 1
		}
		fmt.Fprintf(&xml, `<multipleChoiceQuestion id="demo-%d" evaluationEnabled="true" maxPoints="1" awardedPoints="%d" status="%s">
			<direction><text>Contoh %d</text></direction>
			<answers correctAnswerIndex="1" userAnswerIndex="%d">
				<answer><text>A</text></answer><answer><text>B</text></answer>
			</answers>
		</multipleChoiceQuestion>`, i, points, status, i, points)
	}
	xml.WriteString(`</questions><groups /></quizReport>`)

	report, err := ParseDetailedResults(xml.String())
	if err != nil {
		t.Fatalf("ParseDetailedResults returned error: %v", err)
	}

	if report.Version != "2" {
		t.Fatalf("expected version 2, got %q", report.Version)
	}
	if report.Summary == nil {
		t.Fatalf("expected summary to be parsed")
	}
	if report.Summary.Passed || report.Summary.Percent != 21.9 {
		t.Fatalf("summary mismatch: %+v", report.Summary)
	}
	if len(report.Questions) != total {
		t.Fatalf("expected %d questions, got %d", total, len(report.Questions))
	}
	for i, q := range report.Questions {
		want := "A"
		if i < 14 {
			want = "B"
		}
		if q.ID != fmt.Sprintf("demo-%d", i+1) || q.Type != "multipleChoiceQuestion" || q.UserAnswer != want || q.CorrectAnswer != "B" {
			t.Fatalf("question %d: got id=%q type=%q user=%q key=%q", i+1, q.ID, q.Type, q.UserAnswer, q.CorrectAnswer)
		}
	}
	if report.PassingPercent == nil || *report.PassingPercent != 25 {
		t.Fatalf("expected passingPercent 25 from quizSettings, got %v", report.PassingPercent)
	}
}

// TestParseRejectsDeeplyNestedXML verifies the parser caps nesting depth so a malicious
// deeply-nested payload cannot exhaust the stack (review iSpring F5, Task 29).
func TestParseRejectsDeeplyNestedXML(t *testing.T) {
	deep := strings.Repeat("<a>", 200) + strings.Repeat("</a>", 200)
	if _, err := ParseDetailedResults(deep); err == nil {
		t.Fatal("expected depth-limit error, got nil")
	}
}

// TestParseRejectsOversizedInput verifies the parser rejects input beyond the size cap.
func TestParseRejectsOversizedInput(t *testing.T) {
	// ~3MB of content — beyond the 2MB cap.
	big := "<quizReport><questions>" + strings.Repeat("<multipleChoiceQuestion id=\"Q\" awardedPoints=\"1\" maxPoints=\"1\"><answers><answer><text>x</text></answer></answers></multipleChoiceQuestion>", 200000) + "</questions></quizReport>"
	if _, err := ParseDetailedResults(big); err == nil {
		t.Fatal("expected size-limit error, got nil")
	}
}
