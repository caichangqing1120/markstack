package publication

import (
	"markstack/internal/markdownmedia"
)

// A build uses the default retention cap unless a quota test sets a smaller one.
var testPublicationImageBudgetLimit int

func newPublicationImageBudget() *markdownmedia.ImageBudget {
	return markdownmedia.NewImageBudget(testPublicationImageBudgetLimit)
}
