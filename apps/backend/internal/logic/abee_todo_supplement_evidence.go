package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// Old object-shaped JSONB receipts retained mention values but not their JSON
// key order. A same-version remote source can recover the lost representation.
// The caller must still compare the entire evidence to the original SHA256.
func restoreAbeeTodoSupplementMentionBytes(ctx context.Context, reader abeeTodoSourceReader, evidence *AbeeTodoEvidence) error {
	if reader == nil || evidence == nil {
		return fmt.Errorf("legacy supplement requires original source reader")
	}
	for _, sources := range [][]AbeeTodoEvidenceSource{evidence.Sources, evidence.ContextSources} {
		for i := range sources {
			source := &sources[i]
			if len(source.Mentions) == 0 {
				continue
			}
			messages, err := reader.GetMessageContents(ctx, source.Handle)
			if err != nil {
				return err
			}
			matched := 0
			for _, message := range messages {
				if message.MessageID != source.Handle {
					continue
				}
				matched++
				if message.ChatID == "" && !source.FromOtherChat {
					message.ChatID = evidence.ChatID
				}
				version, err := abeeTodoMessageVersion(message)
				if err == nil && version != source.Version {
					if saved, ok := evidence.rootMetadata[source.Handle]; ok && saved.Version == source.Version {
						if normalized, verified := canonicalAbeeTodoRoot(message, saved, evidence.ChatID); verified {
							version, err = abeeTodoMessageVersion(normalized)
						}
					}
				}
				if err != nil || version != source.Version || message.Deleted || message.ChatID != evidence.ChatID || message.Sender.ID != source.SenderOpenID || !sameAbeeTodoMentionValues(source.Mentions, message.Mentions) {
					return fmt.Errorf("legacy supplement source or mention values changed")
				}
				source.Mentions = message.Mentions
			}
			if matched != 1 {
				return fmt.Errorf("legacy supplement original is unavailable or ambiguous")
			}
		}
	}
	return nil
}

func sameAbeeTodoMentionValues(a, b []json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	decode := func(raw json.RawMessage) (any, error) {
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		var value, extra any
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		if d.Decode(&extra) != io.EOF {
			return nil, fmt.Errorf("invalid mention JSON")
		}
		return value, nil
	}
	for i := range a {
		x, errA := decode(a[i])
		y, errB := decode(b[i])
		if errA != nil || errB != nil || !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}
