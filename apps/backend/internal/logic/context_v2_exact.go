package logic

import (
	"strings"

	contextsearch "gateai_aicp/packages/context-search"
)

type contextV2MongoQuery struct {
	ExactTerm  string
	TextSearch string
	HardExact  bool
}

func contextV2MongoQueryPlan(query, recallTerms string, exactEnabled bool) contextV2MongoQuery {
	if !exactEnabled {
		return contextV2MongoQuery{TextSearch: recallTerms}
	}
	exact, hard := contextsearch.ExactQuery(query)
	if !hard {
		return contextV2MongoQuery{TextSearch: recallTerms}
	}
	if phrase, quoted := contextsearch.QuotedExactQuery(query); quoted {
		phraseTerms := strings.Join(strings.Fields(recallTerms), " ")
		if phraseTerms == "" {
			phraseTerms = phrase
		}
		return contextV2MongoQuery{TextSearch: phraseTerms, HardExact: true}
	}
	return contextV2MongoQuery{ExactTerm: exact, HardExact: true}
}

func contextV2QueryRequiresHardExact(query string) bool {
	_, hard := contextsearch.ExactQuery(query)
	return hard
}

func contextV2CandidateMatchesHardExact(candidate contextV2Candidate, query string) bool {
	exact, hard := contextsearch.ExactQuery(query)
	if !hard {
		return true
	}
	for _, value := range []string{candidate.Title, candidate.PathText, candidate.Content} {
		if strings.Contains(contextsearch.NormalizeExact(value), exact) {
			return true
		}
	}
	return false
}

func contextV2CandidateMatchTier(candidate contextV2Candidate, query string) int {
	exact, hard := contextsearch.ExactQuery(query)
	if !hard {
		exact = contextsearch.NormalizeExact(query)
	}
	if exact == "" {
		return 0
	}
	for _, value := range []string{candidate.Title, candidate.PathText, candidate.Content} {
		if strings.Contains(contextsearch.NormalizeExact(value), exact) {
			return 1
		}
	}
	return 0
}
