package search

import contextsearch "gateai_aicp/packages/context-search"

const TokenizerVersion = contextsearch.TokenizerVersion
const ExactExtractorVersion = contextsearch.ExactExtractorVersion

// Tokenizer remains an alias so existing Data call sites keep their stable
// package API while sharing the exact implementation with Backend Context V2.
type Tokenizer = contextsearch.Tokenizer
