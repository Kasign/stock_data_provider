package service

import "time"

// preferPITSourceRevision 保证同一来源的历史版本优先按来源业务可用时间排序。
// 质量分仅用于不同来源之间的候选比较，不能让同一来源的旧版本覆盖新修订。
func preferPITSourceRevision(candidateSource string, candidateAvailableAt time.Time, candidateScore int, currentSource string, currentAvailableAt time.Time, currentScore int) bool {
	if currentSource == "" {
		return true
	}
	if candidateSource == currentSource {
		return candidateAvailableAt.After(currentAvailableAt)
	}
	return candidateScore > currentScore ||
		(candidateScore == currentScore && candidateAvailableAt.After(currentAvailableAt))
}
