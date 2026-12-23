package receipts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

// receiptVersion names how a receipt is made and answered. It opens the answers' hash, so a receipt another version
// made never matches: a change to what the reader hears, or to how the table answers, is a new version.
const receiptVersion = "adamic-receipt-v1"

// A Receipt is what one run asked of its tree and what the tree answered: Questions, their text, and Answers, one hash
// over every answer in the questions' order. A receipt that doesn't match can't say which answer moved.
type Receipt struct {
	Questions string `json:"questions"`
	Answers   string `json:"answers"`
}

// ReceiptOf is questions answered by table.
func ReceiptOf(questions Questions, table *Table) Receipt {
	return Receipt{Questions: questions.Text(), Answers: answersOf(questions, table)}
}

// Matches says table answers everything receipt asked as its own tree did. An error is a receipt that can't be read,
// which matches nothing.
func (receipt Receipt) Matches(table *Table) (bool, error) {
	questions, questionsError := ParseQuestions(receipt.Questions)
	if questionsError != nil {
		return false, questionsError
	}
	return answersOf(questions, table) == receipt.Answers, nil
}

// NameOf is the name questions, a receipt's text of them, are kept under: their own hash, so passes that asked the same
// name one copy.
func NameOf(questions string) string {
	sum := sha256.Sum256([]byte(questions))
	return hex.EncodeToString(sum[:])
}

func answersOf(questions Questions, table *Table) string {
	asked := make([]Question, 0, len(questions))
	for question := range questions {
		asked = append(asked, question)
	}
	slices.SortFunc(asked, func(one Question, other Question) int {
		if one.line() < other.line() {
			return -1
		}
		return 1
	})
	hash := sha256.New()
	fmt.Fprintf(hash, "%s %d\n", receiptVersion, len(asked))
	for _, question := range asked {
		answer := table.Answer(question)
		fmt.Fprintf(hash, "%s%d\n%s\n", question.line(), len(answer), answer)
	}
	return hex.EncodeToString(hash.Sum(nil))
}
