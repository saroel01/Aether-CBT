package ispring

import (
	"reflect"
	"testing"
)

func TestWordBankReadsCurrentAndLegacyIsianByPosition(t *testing.T) {
	report, err := ParseDetailedResults(`<quizReport xmlns="http://www.ispringsolutions.com/ispring/quizbuilder/quizresults"><questions>
		<wordBankQuestion id="current" status="incorrect" awardedPoints="0" maxPoints="10">
			<details><text>Choose:</text><blank userAnswer="Green" correct="false">Blue</blank><text> and </text><blank correct="false">Red</blank><text> with </text><blank userAnswer="Gold" correct="true">Gold</blank></details>
		</wordBankQuestion>
		<wordBankQuestion id="legacy" status="incorrect"><details><word>Round</word><word userAnswer="Square" correct="true">Square</word></details></wordBankQuestion>
		<wordBankQuestion id="not-answered" status="incorrect"><details><blank correct="false">Left</blank><blank correct="false">Right</blank></details></wordBankQuestion>
	</questions></quizReport>`)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		display, correct, state string
		blanks                  []string
	}{
		{"Green; ______; Gold", "Blue; Red; Gold", "answered", []string{"Green", "", "Gold"}},
		{"______; Square", "Round; Square", "answered", []string{"", "Square"}},
		{"______; ______", "Left; Right", "empty", []string{"", ""}},
	}
	if len(report.Questions) != len(want) {
		t.Fatalf("got %d questions, want %d", len(report.Questions), len(want))
	}
	for i, q := range report.Questions {
		if q.UserAnswer != want[i].display || q.CorrectAnswer != want[i].correct {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", q.ID, q.UserAnswer, q.CorrectAnswer, want[i].display, want[i].correct)
		}
		if q.AnswerState != want[i].state {
			t.Errorf("%s: answer state = %q, want %q", q.ID, q.AnswerState, want[i].state)
		}
		if !reflect.DeepEqual(q.UserBlanks, want[i].blanks) {
			t.Errorf("%s: answer slots = %q, want %q", q.ID, q.UserBlanks, want[i].blanks)
		}
	}
}

func TestAnswerEvidenceSeparatesBlankWrongAndUnknownWithoutRegrading(t *testing.T) {
	cases := []struct {
		name, element, want string
	}{
		{"wrong choice", `<multipleChoiceQuestion status="incorrect"><answers userAnswerIndex="1"><answer>True</answer><answer>False</answer></answers></multipleChoiceQuestion>`, "answered"},
		{"choice left blank at timeout", `<multipleChoiceQuestion status="incorrect" usedAttempts="1"><answers correctAnswerIndex="0"><answer>True</answer><answer>False</answer></answers></multipleChoiceQuestion>`, "empty"},
		{"choice with invalid index", `<multipleChoiceQuestion status="incorrect"><answers userAnswerIndex="99"><answer>True</answer></answers></multipleChoiceQuestion>`, "unknown"},
		{"choice missing payload", `<multipleChoiceQuestion status="incorrect"/>`, "unknown"},
		{"multiple response left blank", `<multipleResponseQuestion status="incorrect"><answers><answer correct="true">A</answer><answer selected="false">B</answer></answers></multipleResponseQuestion>`, "empty"},
		{"multiple response selected wrong", `<multipleResponseQuestion status="incorrect"><answers><answer correct="true">A</answer><answer selected="true">B</answer></answers></multipleResponseQuestion>`, "answered"},
		{"matching left blank", `<matchingQuestion status="incorrect"><premises><premise>A</premise></premises><responses><response>B</response></responses><matches><match premiseIndex="0" responseIndex="0"/></matches></matchingQuestion>`, "empty"},
		{"matching supplied", `<matchingQuestion status="incorrect"><premises><premise>A</premise></premises><responses><response>B</response></responses><userAnswer><match premiseIndex="0" responseIndex="0"/></userAnswer></matchingQuestion>`, "answered"},
		{"sequence without explicit order despite original indices and usedAttempts", `<sequenceQuestion status="incorrect" usedAttempts="1"><answers><answer originalIndex="1">B</answer><answer originalIndex="0">A</answer></answers></sequenceQuestion>`, "unknown"},
		{"sequence explicitly skipped", `<sequenceQuestion status="skipped"><answers><answer originalIndex="1">B</answer><answer originalIndex="0">A</answer></answers></sequenceQuestion>`, "empty"},
		{"sequence explicitly ordered", `<sequenceQuestion status="incorrect"><answers><answer originalIndex="1" userDefinedPosition="0">B</answer><answer originalIndex="0" userDefinedPosition="1">A</answer></answers></sequenceQuestion>`, "answered"},
		{"sequence with neither positions nor original indices", `<sequenceQuestion status="incorrect"><answers><answer>A</answer><answer>B</answer></answers></sequenceQuestion>`, "unknown"},
		{"ambiguous sequence contradictory to final status", `<sequenceQuestion status="correct" awardedPoints="10" maxPoints="10"><answers><answer originalIndex="0">A</answer><answer originalIndex="1">B</answer></answers></sequenceQuestion>`, "unknown"},
		{"partial blank answer", `<fillInTheBlankQuestion status="partially"><details><blank/><blank userAnswer="B"/></details></fillInTheBlankQuestion>`, "answered"},
		{"essay awaits manual evaluation", `<essayQuestion status="ungraded"><userAnswer>Belum diperiksa</userAnswer></essayQuestion>`, "answered"},
		{"unknown type", `<newQuestionType status="incorrect"><details/></newQuestionType>`, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ParseDetailedResults("<quizReport><questions>" + tc.element + "</questions></quizReport>")
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Questions) != 1 {
				t.Fatalf("got %d questions, want 1", len(report.Questions))
			}
			q := report.Questions[0]
			if q.AnswerState != tc.want {
				t.Errorf("answer state = %q, want %q", q.AnswerState, tc.want)
			}
			if tc.name == "sequence without explicit order despite original indices and usedAttempts" {
				if q.Status != "incorrect" || !reflect.DeepEqual(q.UserOrder, []string{"B", "A"}) || q.UsedAttempts != 1 {
					t.Errorf("legacy grading evidence must not change: %+v", q)
				}
			}
		})
	}
}
