package tgbot

import (
	"fmt"
	"strings"

	"github.com/tychoish/grip"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/infra"
	"github.com/tychoish/odem/pkg/selector"
)

func (b *bot) selectFor(requirement dispatch.MinutesAppQueryType) stateFn {
	switch requirement {
	case dispatch.MinutesAppQueryTypeOperation:
		return b.keyboardMinutesAppQueries()
	case dispatch.MinutesAppQueryTypeLeader:
		return b.promptFor(dispatch.MinutesAppQueryTypeLeader, "which singer are you looking for?", b.captureLeader)
	case dispatch.MinutesAppQueryTypeSong:
		return b.promptFor(dispatch.MinutesAppQueryTypeSong, "which song (title or page number) are you looking for?", b.captureSong)
	case dispatch.MinutesAppQueryTypeSinging:
		return b.promptFor(dispatch.MinutesAppQueryTypeSinging, "which singing are you looking for?", b.captureSinging)
	case dispatch.MinutesAppQueryTypeYear:
		return b.promptFor(dispatch.MinutesAppQueryTypeYear, "which year would you like to filter by?", b.captureYears)
	case dispatch.MinutesAppQueryTypeKey:
		return b.promptFor(dispatch.MinutesAppQueryTypeKey, "what key would you like to filter by?", b.captureKey)
	case dispatch.MinutesAppQueryTypeLocality:
		return b.promptFor(dispatch.MinutesAppQueryTypeLocality, "what locality would you like to filter by (state codes)?", b.captureLocality)
	case dispatch.MinutesAppQueryTypeWord:
		return b.promptFor(dispatch.MinutesAppQueryTypeWord, "what word would you like to find?", b.captureWord)
	case dispatch.MinutesAppQueryTypeInvalid:
		b.sendMarkdown(fmt.Sprintf("❗invalid option: `%s`: %s. Let's start over! ⏪", requirement, requirement.Validate()))
		return b.resetState()
	case dispatch.MinutesAppQueryTypeUnknown:
		b.sendPlain("❗Sorry, something went wrong: we need to start over... 😞")
		return b.resetState()
	default:
		b.sendMarkdown(fmt.Sprintf("Sorry, got an invalid option(`%s`: %s) and need to start over 😥", requirement, requirement.Validate()))
		return b.resetState()
	}
}

func (b *bot) searchParams(input string) *infra.SearchParams {
	return (&infra.SearchParams{}).With(strings.TrimSpace(input)).WithoutInteractive().UseFirstResult()
}

func (b *bot) promptFor(queryType dispatch.MinutesAppQueryType, prompt string, handler func(string) stateFn) stateFn {
	b.queryState.pendingRequirement = &queryType
	grip.Debug(b.grip("selecting").KV("type", queryType))
	b.sendMarkdown(prompt)
	return b.setState(StateIDAwaitingInput, b.wrapInputAsHandler(handler, nil))
}

// captureNameResult is the shared success/failure path for capture functions
// that resolve a lookup to a string stored in queryState.params.Name.
// name is a lazy accessor called only when err == nil, so nil-pointer
// results from pointer-returning selectors are safe.
func (b *bot) captureNameResult(queryType dispatch.MinutesAppQueryType, input, noun string, err error, retry func(string) stateFn, result func() string) stateFn {
	if err != nil {
		return b.captureRetry(fmt.Sprintf("couldn't find %s matching `%s`", noun, input), retry)
	}
	b.queryState.selectionAttempts = 0
	b.queryState.params.Name = result()
	b.queryState.has.Add(queryType)
	return b.discoverNext()
}

func (b *bot) captureYears(value string) stateFn {
	trimmed := strings.TrimSpace(value)
	if strings.EqualFold(trimmed, "all") || trimmed == "0" {
		b.queryState.selectionAttempts = 0
		b.queryState.params.Years = nil
		b.queryState.has.Add(dispatch.MinutesAppQueryTypeYear)
		return b.discoverNext()
	}
	tokens := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(tokens) == 0 {
		return b.captureRetry(fmt.Sprintf("couldn't parse years from `%s`", value), b.captureYears)
	}
	var years []int
	for _, tok := range tokens {
		resolved, err := selector.Years(b.searchParams(tok))
		if err != nil {
			return b.captureRetry(fmt.Sprintf("couldn't parse years from `%s`", value), b.captureYears)
		}
		for _, y := range resolved {
			if y != 0 {
				years = append(years, y)
			}
		}
	}
	b.queryState.selectionAttempts = 0
	b.queryState.params.Years = years
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeYear)
	return b.discoverNext()
}

func (b *bot) captureLocality(value string) stateFn {
	var resolved []string
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		loc, err := selector.Locality(b.searchParams(part))
		if err != nil {
			return b.captureRetry(fmt.Sprintf("couldn't find locality matching `%s`", value), b.captureLocality)
		}
		resolved = append(resolved, string(loc))
	}
	if len(resolved) == 0 {
		return b.captureRetry(fmt.Sprintf("couldn't find locality matching `%s`", value), b.captureLocality)
	}
	b.queryState.selectionAttempts = 0
	b.queryState.params.Name = strings.Join(resolved, ", ")
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeLocality)
	return b.discoverNext()
}

func (b *bot) captureLeader(value string) stateFn {
	l, err := selector.Leader(b.ctx, b.db, b.searchParams(value))
	return b.captureNameResult(dispatch.MinutesAppQueryTypeLeader, value, "leader", err, b.captureLeader, func() string { return l.Name })
}

func (b *bot) captureSong(value string) stateFn {
	s, err := selector.Song(b.ctx, b.db, b.searchParams(value))
	if err != nil {
		return b.captureRetry(fmt.Sprintf("couldn't find song matching `%s`", value), b.captureSong)
	}
	b.queryState.selectionAttempts = 0
	b.queryState.params.Song = s.PageNum
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeSong)
	return b.discoverNext()
}

func (b *bot) captureSinging(value string) stateFn {
	s, err := selector.Singing(b.ctx, b.db, b.searchParams(value))
	return b.captureNameResult(dispatch.MinutesAppQueryTypeSinging, value, "singing", err, b.captureSinging, func() string { return s.SingingName })
}

func (b *bot) captureKey(value string) stateFn {
	key, err := selector.Key(b.ctx, b.db, b.searchParams(value))
	return b.captureNameResult(dispatch.MinutesAppQueryTypeKey, value, "key", err, b.captureKey, func() string { return key })
}

func (b *bot) captureWord(value string) stateFn {
	value = strings.TrimSpace(value)
	if value == "" {
		return b.captureRetry("please enter a word or phrase to search for", b.captureWord)
	}
	b.queryState.selectionAttempts = 0
	b.queryState.params.Name = value
	b.queryState.has.Add(dispatch.MinutesAppQueryTypeWord)
	return b.discoverNext()
}
