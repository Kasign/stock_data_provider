package service

import "time"

// samePITSourceRevisionPriority 判断两个候选是否处于相同的历史选择优先级。
func samePITSourceRevisionPriority(candidateSource string, candidateAvailableAt time.Time, candidateScore int,
	currentSource string, currentAvailableAt time.Time, currentScore int) bool {
	if candidateSource == currentSource {
		return candidateAvailableAt.Equal(currentAvailableAt)
	}
	return candidateScore == currentScore && candidateAvailableAt.Equal(currentAvailableAt)
}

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
