package chatimage

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	MaxCount = 5
	MaxBytes = 10 << 20
)

var ErrUnderstanding = errors.New("image_analysis_failed: the configured models could not understand the submitted images")

func DecodeDataURI(data string) ([]byte, string, error) {
	if !strings.HasPrefix(data, "data:") {
		return nil, "", fmt.Errorf("not a data URI")
	}
	mediaType, encoded, ok := strings.Cut(data[len("data:"):], ";base64,")
	if !ok {
		return nil, "", fmt.Errorf("unsupported data URI encoding (expected base64)")
	}
	decoded, err := DecodeBase64(encoded)
	return decoded, strings.ToLower(mediaType), err
}

func DecodeBase64(encoded string) ([]byte, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxBytes) {
		return nil, fmt.Errorf("image exceeds the %d byte limit", MaxBytes)
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 image data: %w", err)
	}
	if len(decoded) > MaxBytes {
		return nil, fmt.Errorf("image exceeds the %d byte limit", MaxBytes)
	}
	return decoded, nil
}

func AnalysisPrompt(query string) string {
	if strings.TrimSpace(query) == "" {
		return "请分析这张图片的内容。如果包含文字，请提取关键文字信息；如果是自然图片，请描述其主要内容。用简洁的中文回答。"
	}
	return fmt.Sprintf(
		"用户的问题是：%s\n\n请分析图片中与用户问题相关的内容。"+
			"如果图片包含文字/文档/表格，请提取与问题相关的关键信息。"+
			"如果是自然图片/截图/图表，请描述与问题相关的视觉内容。"+
			"用简洁的中文回答，只输出分析结果。",
		query,
	)
}
