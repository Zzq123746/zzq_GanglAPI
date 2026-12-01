package service

import (
	"fmt"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	MaxAPIDocsContentBytes = 256 * 1024
	MaxFAQContentBytes     = 64 * 1024
)

func validateSiteContent(docs, faq string) error {
	for _, field := range []struct {
		name  string
		value string
		limit int
	}{
		{"api_docs_content", docs, MaxAPIDocsContentBytes},
		{"faq_content", faq, MaxFAQContentBytes},
	} {
		if len(field.value) > field.limit || !utf8.ValidString(field.value) {
			return infraerrors.BadRequest("INVALID_SITE_CONTENT", fmt.Sprintf("%s must be UTF-8 text of at most %d KB", field.name, field.limit/1024))
		}
	}
	return nil
}
