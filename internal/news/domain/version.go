package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"strconv"
	"strings"
	"time"
)

// BuildVersionFingerprint 生成新闻内容版本指纹。
// 仅纳入来源侧可形成版本的元数据与内容；Provider 摘要、采集时间和查询上下文不参与。
func BuildVersionFingerprint(candidate Candidate, content ContentLayers) string {
	digest := sha256.New()
	writeFingerprintField(digest, "news-content-v1")
	writeFingerprintField(digest, normalizeCandidateText(candidate.Title))
	writeFingerprintField(digest, strings.TrimSpace(candidate.PublisherName))
	writeFingerprintField(digest, strings.ToLower(strings.TrimSpace(candidate.PublisherDomain)))
	writeFingerprintField(digest, normalizeCandidateText(candidate.Author))
	// URL、ProviderItemID 和 SourceItemID 都是身份信息，不属于内容版本。
	writeFingerprintField(digest, publishedTimeFingerprint(candidate))
	if publishedDate := strings.TrimSpace(candidate.PublishedDate); publishedDate != "" {
		writeFingerprintField(digest, publishedDate)
	}
	writeFingerprintField(digest, normalizeCandidateText(content.SourceSummary))
	writeFingerprintField(digest, string(content.SourceSummaryOrigin))
	writeFingerprintField(digest, content.BodyDeclaredTypeRaw)
	writeFingerprintField(digest, content.ExternalBodyReference)
	writeFingerprintField(digest, strconv.Itoa(len(content.Attachments)))
	for _, attachment := range content.Attachments {
		writeFingerprintField(digest, attachment.RawURL)
		writeFingerprintField(digest, attachment.URL)
		writeFingerprintField(digest, attachment.RawMediaType)
		writeFingerprintField(digest, attachment.MediaType)
		writeFingerprintField(digest, attachment.RawLength)
		if attachment.Length == nil {
			writeFingerprintField(digest, "length:none")
		} else {
			writeFingerprintField(digest, "length:"+strconv.FormatInt(*attachment.Length, 10))
		}
		writeFingerprintField(digest, normalizeCandidateText(attachment.Title))
		writeFingerprintField(digest, strings.Join(attachment.ValidationIssues, ","))
	}

	if content.Body == nil {
		writeFingerprintField(digest, "body:none")
	} else if body := NormalizeContentLayers(ContentLayers{Body: content.Body}).Body; body == nil {
		writeFingerprintField(digest, "body:none")
	} else {
		writeFingerprintField(digest, "body:present")
		writeFingerprintField(digest, string(body.Origin))
		writeFingerprintField(digest, string(body.Format))
		writeFingerprintField(digest, string(body.Kind))
		writeFingerprintField(digest, strings.ReplaceAll(body.Text, "\r\n", "\n"))
	}

	return hex.EncodeToString(digest.Sum(nil))
}

func publishedTimeFingerprint(candidate Candidate) string {
	if candidate.PublishedAt != nil {
		return candidate.PublishedAt.UTC().Format(time.RFC3339Nano)
	}
	return strings.TrimSpace(candidate.PublishedAtRaw)
}

func writeFingerprintField(digest hash.Hash, value string) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(value)))
	_, _ = digest.Write(size[:])
	_, _ = digest.Write([]byte(value))
}
