package jav

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TitleTranslationRunResult is the executor-facing outcome of translating one
// favorite's title. It carries enough classification for the unified kernel to
// decide whether a failure is retryable without knowing LLM details.
type TitleTranslationRunResult struct {
	Succeeded bool
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}

// ActorFillRunResult is the executor-facing outcome of resolving one actor.
type ActorFillRunResult struct {
	Succeeded bool
	NotFound  bool
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}

// TitleTranslationAvailable reports whether a manual or queued translation can
// run. The executor uses it to fail early with the same actionable message the
// single-video button shows.
func (s *Service) TitleTranslationAvailable() bool {
	return s.translator != nil && s.translator.Available()
}

// ValidateTitleTranslationTask checks the preconditions the detail-panel
// action historically reported synchronously. The executor still re-checks
// them so a task cannot bypass the domain rules.
func (s *Service) ValidateTitleTranslationTask(videoID int64) error {
	if !s.TitleTranslationAvailable() {
		return fmt.Errorf("尚未配置 LLM 片名翻译，请先在「设置 → 片名翻译」中填写接口地址、模型与 API Key")
	}
	d, err := s.repo.Get(videoID)
	if err != nil {
		return fmt.Errorf("读取刮削记录失败：%w", err)
	}
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("该视频还没有可翻译的刮削标题")
	}
	return nil
}

// TitleTranslationCandidateIDs lists every scraped favorite that still needs a
// first translation or a retry after a previous failure.
func (s *Service) TitleTranslationCandidateIDs() ([]int64, error) {
	return s.repo.ListTitleTranslationCandidates()
}

// TitleTranslationRefreshCandidateIDs lists the subset whose stored translation
// is stale for the current prompt/model/title version. The task kernel creates
// one task per returned id; a translator without the optional versioner keeps
// the legacy refresh-everything behaviour.
func (s *Service) TitleTranslationRefreshCandidateIDs() ([]int64, error) {
	candidates, err := s.repo.ListTitleRetranslationCandidates()
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return []int64{}, nil
	}
	versioner, versioned := s.translator.(TitleVersioner)
	if !versioned {
		ids := make([]int64, len(candidates))
		for i, candidate := range candidates {
			ids[i] = candidate.VideoID
		}
		return ids, nil
	}
	titles := make([]string, len(candidates))
	for i, candidate := range candidates {
		titles[i] = candidate.Title
	}
	versions, err := versioner.TitleVersions(titles)
	if err != nil {
		return nil, fmt.Errorf("读取当前译名版本失败：%w", err)
	}
	if len(versions) != len(candidates) {
		return nil, fmt.Errorf("译名版本数量不匹配：%d 条候选，%d 个版本", len(candidates), len(versions))
	}
	ids := make([]int64, 0, len(candidates))
	for i, candidate := range candidates {
		if strings.TrimSpace(candidate.TitleZh) == "" ||
			candidate.TitleZhError != "" ||
			candidate.Version != versions[i] {
			ids = append(ids, candidate.VideoID)
		}
	}
	return ids, nil
}

// RunTitleTranslationTask translates one favorite. It deliberately bypasses
// the legacy in-memory queue: the unified kernel owns retry/backoff and history,
// while the domain columns still remain the source of truth for the result.
func (s *Service) RunTitleTranslationTask(ctx context.Context, videoID int64) TitleTranslationRunResult {
	if s.translator == nil || !s.translator.Available() {
		return TitleTranslationRunResult{
			ErrorCode: ErrorTitleTranslation,
			Error:     "尚未配置 LLM 片名翻译，请先在「设置 → 片名翻译」中填写接口地址、模型与 API Key",
			Message:   "片名翻译未配置",
		}
	}
	d, err := s.repo.Get(videoID)
	if err != nil {
		return TitleTranslationRunResult{
			ErrorCode: ErrorDatabase,
			Error:     err.Error(),
			Message:   "无法读取刮削记录",
			Retryable: true,
		}
	}
	title := strings.TrimSpace(d.Title)
	if title == "" {
		return TitleTranslationRunResult{
			ErrorCode: ErrorTitleTranslation,
			Error:     "该视频还没有可翻译的刮削标题",
			Message:   "没有可翻译的标题",
		}
	}
	version := ""
	if versioner, ok := s.translator.(TitleVersioner); ok {
		versions, versionErr := versioner.TitleVersions([]string{title})
		if versionErr != nil {
			return TitleTranslationRunResult{
				ErrorCode: ErrorTitleTranslation,
				Error:     versionErr.Error(),
				Message:   "无法计算译名版本",
				Retryable: true,
			}
		}
		if len(versions) != 1 {
			return TitleTranslationRunResult{
				ErrorCode: ErrorTitleTranslation,
				Error:     "译名版本数量不匹配",
				Message:   "无法计算译名版本",
			}
		}
		version = versions[0]
	}

	requestCtx, cancel := context.WithTimeout(ctx, titleTranslationTimeout)
	defer cancel()
	translated, err := s.translator.TranslateTitle(requestCtx, title)
	if err != nil {
		if ctx.Err() != nil {
			return TitleTranslationRunResult{
				ErrorCode: "cancelled",
				Error:     ctx.Err().Error(),
				Message:   "已取消",
			}
		}
		s.recordTitleTranslationFailure(videoID, d.TitleZh, err.Error())
		return TitleTranslationRunResult{
			ErrorCode: ErrorTitleTranslation,
			Error:     err.Error(),
			Message:   "片名翻译请求失败",
			Retryable: true,
		}
	}
	translated = strings.TrimSpace(translated)
	if translated == "" {
		s.recordTitleTranslationFailure(videoID, d.TitleZh, "LLM 返回了空的翻译结果")
		return TitleTranslationRunResult{
			ErrorCode: ErrorTitleTranslation,
			Error:     "LLM 返回了空的翻译结果",
			Message:   "翻译结果为空",
			Retryable: true,
		}
	}
	if err := s.repo.SetTitleTranslationVersion(videoID, translated, version, ""); err != nil {
		return TitleTranslationRunResult{
			ErrorCode: ErrorDatabase,
			Error:     err.Error(),
			Message:   "保存译文失败",
			Retryable: true,
		}
	}
	s.emitUpdate(videoID)
	return TitleTranslationRunResult{Succeeded: true, Message: "已写入中文译名"}
}

func (s *Service) recordTitleTranslationFailure(videoID int64, previousZh, failure string) {
	var err error
	if strings.TrimSpace(previousZh) != "" {
		err = s.repo.SetTitleTranslationFailure(videoID, failure)
	} else {
		err = s.repo.SetTitleTranslationVersion(videoID, "", "", failure)
	}
	if err != nil {
		s.log.Error("jav title translation failure save failed", "videoId", videoID, "errorCode", ErrorDatabase, "err", err)
	}
	s.emitUpdate(videoID)
}

// MissingActorNames returns every indexed actor that has no profile and no
// merged alias with a profile. It is the queue producer behind 补全演员信息.
func (s *Service) MissingActorNames() ([]string, error) {
	if s.resolver == nil {
		return nil, fmt.Errorf("actor profile provider not configured")
	}
	actors, err := s.aggregateActors()
	if err != nil {
		return nil, err
	}
	profiles, err := s.profilesByName()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(actors))
	for _, actor := range actors {
		if profiles[actor.Name] != nil {
			continue
		}
		merged := false
		for _, alias := range actor.Aliases {
			if profiles[alias] != nil {
				merged = true
				break
			}
		}
		if !merged {
			names = append(names, actor.Name)
		}
	}
	return names, nil
}

// PrepareScrapeTask makes the legacy jav_scrape_tasks row runnable for one
// unified-kernel attempt. The unified task owns retry budgets, so a failed
// domain row is reset before a new attempt; a successful row stays untouched
// unless the user explicitly requested a force scrape.
func (s *Service) PrepareScrapeTask(videoID int64, force bool) error {
	d, err := s.repo.Get(videoID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && d.OverrideMode == OverrideSkip {
		return s.repo.PrepareTask(videoID, false)
	}
	if err == nil && d.ScrapeStatus == StatusSucceeded && !force {
		return s.repo.PrepareTask(videoID, false)
	}
	return s.repo.PrepareTask(videoID, true)
}

// ScrapeCandidateIDs filters a batch request using the same rules as the old
// library-wide scheduler: skipped and (when onlyUnprocessed) successful rows
// stay out. It does not mutate business state.
func (s *Service) ScrapeCandidateIDs(videoIDs []int64, onlyUnprocessed bool) ([]int64, error) {
	out := make([]int64, 0, len(videoIDs))
	for _, videoID := range videoIDs {
		d, err := s.repo.Get(videoID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
		if err == nil {
			if d.OverrideMode == OverrideSkip {
				continue
			}
			if onlyUnprocessed && d.ScrapeStatus == StatusSucceeded {
				continue
			}
		}
		out = append(out, videoID)
	}
	return out, nil
}

// RunActorFillTask resolves one actor profile for the unified task kernel.
func (s *Service) RunActorFillTask(ctx context.Context, name string) ActorFillRunResult {
	if s.resolver == nil {
		return ActorFillRunResult{
			ErrorCode: ErrorActorProfile,
			Error:     "actor profile provider not configured",
			Message:   "演员资料源未配置",
		}
	}
	profile, err := s.resolver.ResolveActor(ctx, name)
	if err == nil && profile != nil {
		now := time.Now().UnixMilli()
		profile.FetchedAt = &now
		if saveErr := s.persistActorProfiles([]ActorProfile{*profile}, now); saveErr != nil {
			return ActorFillRunResult{
				ErrorCode: ErrorDatabase,
				Error:     saveErr.Error(),
				Message:   "保存演员资料失败",
				Retryable: true,
			}
		}
		s.emitActorUpdate(name, StatusSucceeded)
		return ActorFillRunResult{Succeeded: true, Message: "已补全演员资料"}
	}
	if err == nil {
		s.emitActorUpdate(name, StatusNotFound)
		return ActorFillRunResult{
			NotFound:  true,
			ErrorCode: ErrorNotFound,
			Error:     "provider returned no profile",
			Message:   "数据源没有这位演员的资料",
		}
	}
	if ctx.Err() != nil {
		return ActorFillRunResult{
			ErrorCode: "cancelled",
			Error:     ctx.Err().Error(),
			Message:   "已取消",
		}
	}
	switch lookupErrorKind(err) {
	case "not_found":
		s.emitActorUpdate(name, StatusNotFound)
		return ActorFillRunResult{
			NotFound:  true,
			ErrorCode: ErrorNotFound,
			Error:     err.Error(),
			Message:   "数据源没有这位演员的资料",
		}
	case "blocked":
		return ActorFillRunResult{ErrorCode: ErrorBlocked, Error: err.Error(), Message: "数据源限制了访问"}
	case "parse":
		return ActorFillRunResult{ErrorCode: ErrorParse, Error: err.Error(), Message: "演员资料解析失败"}
	case "retryable", "network":
		return ActorFillRunResult{
			ErrorCode: ErrorNetwork,
			Error:     err.Error(),
			Message:   "查询演员资料失败",
			Retryable: true,
		}
	default:
		return ActorFillRunResult{
			ErrorCode: ErrorActorProfile,
			Error:     err.Error(),
			Message:   "查询演员资料失败",
		}
	}
}
