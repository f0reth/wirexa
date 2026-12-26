package mqttdomain

import (
	"fmt"
	"strings"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

const (
	// maxTopicBytes は MQTT のトピック (UTF-8 エンコード文字列) の最大バイト数。
	maxTopicBytes = 65535
	// fieldTopic はトピックの検証エラーのフィールド名。
	fieldTopic = "topic"
)

// ValidateTopicName は publish 先のトピック名を検証する (MQTT 3.1.1 4.7)。
// トピック名にはワイルドカード (+ と #) を含められない。ブローカーは違反をプロトコル違反として
// 接続ごと切断し、QoS 1/2 ではクライアントが再接続後に同じパケットを再送して切断を繰り返すため、
// 送信前に拒否する。
func ValidateTopicName(topic string) error {
	if err := validateTopicString(topic); err != nil {
		return err
	}
	if strings.ContainsAny(topic, "+#") {
		return &cmn.ValidationError{Field: fieldTopic, Message: "must not contain wildcards (+ or #)"}
	}
	return nil
}

// ValidateTopicFilter は購読・購読解除のトピックフィルターを検証する (MQTT 3.1.1 4.7.1)。
// + は階層全体を占め、# は階層全体を占めて最後に置く。ブローカーによっては位置違反の
// フィルターを受け付けて何にも一致しない購読を作るため、ブローカーに依らず送信前に拒否する。
func ValidateTopicFilter(filter string) error {
	if err := validateTopicString(filter); err != nil {
		return err
	}
	levels := strings.Split(filter, "/")
	for i, level := range levels {
		if strings.Contains(level, "#") && (level != "#" || i != len(levels)-1) {
			return &cmn.ValidationError{Field: fieldTopic, Message: "# must occupy the last level entirely"}
		}
		if strings.Contains(level, "+") && level != "+" {
			return &cmn.ValidationError{Field: fieldTopic, Message: "+ must occupy an entire level"}
		}
	}
	return nil
}

// validateTopicString はトピック名とフィルターに共通の制約 (空でない・NUL を含まない・長さ) を検証する。
func validateTopicString(topic string) error {
	if topic == "" {
		return &cmn.ValidationError{Field: fieldTopic, Message: "is required"}
	}
	if len(topic) > maxTopicBytes {
		return &cmn.ValidationError{Field: fieldTopic, Message: fmt.Sprintf("must be at most %d bytes", maxTopicBytes)}
	}
	if strings.ContainsRune(topic, 0) {
		return &cmn.ValidationError{Field: fieldTopic, Message: "must not contain the null character"}
	}
	return nil
}

// MatchTopic は受信したトピックが購読のフィルターに一致するかを返す。
// 共有購読の接頭辞 ($share/<group>/ と $queue/) は paho のルーターと同じく外して照合する。
func MatchTopic(filter, topic string) bool {
	if strings.HasPrefix(filter, "$share/") {
		if parts := strings.SplitN(filter, "/", 3); len(parts) == 3 {
			filter = parts[2]
		}
	} else {
		filter = strings.TrimPrefix(filter, "$queue/")
	}
	filterLevels := strings.Split(filter, "/")
	topicLevels := strings.Split(topic, "/")
	for i, f := range filterLevels {
		// # は残りの階層すべてに一致する (a/# は a にも一致する)。
		if f == "#" {
			return true
		}
		if i >= len(topicLevels) || (f != "+" && f != topicLevels[i]) {
			return false
		}
	}
	return len(filterLevels) == len(topicLevels)
}
