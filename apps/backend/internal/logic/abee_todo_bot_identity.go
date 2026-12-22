package logic

import (
	"context"
	"fmt"
	"strings"
)

type abeeTodoBotIdentityReader interface {
	CurrentBotOpenID(context.Context) (string, error)
}

func abeeTodoIdentityReader(reader any) (abeeTodoBotIdentityReader, bool) {
	if r, ok := reader.(*abeeTodoRootMetadataReader); ok {
		return abeeTodoIdentityReader(r.abeeTodoHistorySourceReader)
	}
	r, ok := reader.(abeeTodoBotIdentityReader)
	return r, ok
}

func bindAbeeTodoBotIdentity(ctx context.Context, reader any, e AbeeTodoEvidence) (AbeeTodoEvidence, error) {
	r, ok := abeeTodoIdentityReader(reader)
	if !ok {
		return e, nil
	} // In-memory readers carry explicitly constructed evidence.
	if len(e.Sources) == 0 {
		return e, nil
	}
	id, err := r.CurrentBotOpenID(ctx)
	if err != nil || id == "" {
		return AbeeTodoEvidence{}, fmt.Errorf("TODO bot identity evidence unavailable")
	}
	// The application identity is stable across source-family isolation. Bind
	// it even when the current subset contains no bot mention, so a healthy
	// reduced review reconstructs exactly the same identity at execution.
	e.BotOpenID = id
	return e, nil
}

func validateAbeeTodoBotDefaultOwner(e AbeeTodoEvidence, c AbeeTodoExtractCandidate) error {
	if c.Decision != "create" || c.AssigneeKind != "absent" || e.BotOpenID == "" {
		return nil
	}
	if c.SourceSenderOpenID == e.BotOpenID {
		return fmt.Errorf("application cannot be a default Task owner")
	}
	for key, id := range e.mentions[c.SourceHandle] {
		if id != e.BotOpenID {
			continue
		}
		// A bot-directed request must not be converted to an author task merely
		// by dropping the mention. Any separate author commitment is witnessed
		// verbatim and independently reviewed via the existing quote contract.
		if c.ContextIndependenceQuote == "" || strings.Contains(c.ContextIndependenceQuote, key) {
			return fmt.Errorf("bot-addressed source needs a separately witnessed author commitment")
		}
	}
	return nil
}

func requireAbeeTodoNonBotOwners(ctx context.Context, reader any, owners []string) error {
	r, ok := abeeTodoIdentityReader(reader)
	if !ok {
		return nil
	}
	id, err := r.CurrentBotOpenID(ctx)
	if err != nil || id == "" {
		return fmt.Errorf("TODO owner type could not be verified")
	}
	for _, owner := range owners {
		if owner == id {
			return fmt.Errorf("TODO application identity cannot own a Task")
		}
	}
	return nil
}
