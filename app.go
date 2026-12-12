package main

import (
	"context"
	"fmt"
	"time"

	"github.com/pkg/browser"
	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/updatecheck"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the single typed boundary exposed to the Wails frontend.
type App struct {
	ctx  context.Context
	core *appcore.Core
}

func NewApp(core *appcore.Core) *App {
	return &App{core: core}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.core.SetEventSink(func(name string, payload any) {
		runtime.EventsEmit(ctx, name, payload)
	})
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		runtime.EventsEmit(ctx, "source.drop", paths)
	})
	a.core.Start(ctx)
}

func (a *App) shutdown(context.Context) {
	runtime.OnFileDropOff(a.ctx)
	a.core.Stop()
}

func (a *App) Bootstrap() (domain.BootstrapState, error) {
	return a.core.Bootstrap(a.ctx)
}

func (a *App) ListLibraries() ([]domain.Library, error) {
	return a.core.ListLibraries(a.ctx)
}

func (a *App) CreateLibrary(input domain.CreateLibraryInput) (domain.Library, error) {
	return a.core.CreateLibrary(a.ctx, input)
}

func (a *App) SetLibraryCloudProcessing(id string, allowed bool) (domain.Library, error) {
	return a.core.SetLibraryCloudProcessing(a.ctx, id, allowed)
}

func (a *App) ImportSources(input domain.ImportSourcesInput) (domain.JobRef, error) {
	return a.core.ImportSources(a.ctx, input)
}

func (a *App) SyncCatalog(input domain.CatalogSyncInput) (domain.JobRef, error) {
	return a.core.SyncCatalog(a.ctx, input)
}

func (a *App) ChooseSources() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择课程资料",
		Filters: []runtime.FileFilter{{
			DisplayName: "课程资料 (*.pdf;*.pptx;*.docx;*.md;*.markdown;*.txt)",
			Pattern:     "*.pdf;*.pptx;*.docx;*.md;*.markdown;*.txt",
		}},
	})
}

func (a *App) ChooseSourceFolder() (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择课程资料文件夹"})
}

func (a *App) ListDiscoveries() ([]domain.DiscoverySummary, error) {
	return a.core.ListDiscoveries(a.ctx)
}

func (a *App) ResumeDiscovery(id string) (domain.DiscoveryProgress, error) {
	return a.core.ResumeDiscovery(a.ctx, id)
}

func (a *App) StartDiscovery(input domain.DiscoveryInput) (domain.DiscoverySession, error) {
	return a.core.StartDiscovery(a.ctx, input)
}
func (a *App) QueueDiscovery(input domain.DiscoveryInput) (domain.JobRef, error) {
	return a.core.QueueDiscovery(a.ctx, input)
}

func (a *App) GetLearningMap() (domain.LearningMap, error) {
	return a.core.GetLearningMap(a.ctx)
}

func (a *App) ForceConcept(id string, forced bool) error {
	return a.core.ForceConcept(a.ctx, id, forced)
}

func (a *App) GetSettings() (domain.Settings, error) {
	return a.core.GetSettings(a.ctx)
}

func (a *App) SaveSettings(input domain.Settings) error {
	return a.core.SaveSettings(a.ctx, input)
}

func (a *App) SaveAPIKey(value string) error { return a.core.SaveAPIKey(value) }
func (a *App) HasAPIKey() bool               { return a.core.HasAPIKey() }

func (a *App) CheckForUpdates() (domain.UpdateInfo, error) {
	return a.core.CheckForUpdates(a.ctx)
}

func (a *App) OpenReleasePage() error { return browser.OpenURL(updatecheck.ReleasePageURL) }
func (a *App) OpenSourcePage() error  { return browser.OpenURL(updatecheck.SourcePageURL) }

func (a *App) CancelJob(jobID string) error {
	return a.core.CancelJob(jobID)
}

func (a *App) RetryJob(jobID string) error {
	return a.core.RetryJob(jobID)
}

func (a *App) ExportBackup() (string, error) {
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "导出 PageDrill 备份",
		DefaultFilename: fmt.Sprintf("pagedrill-%s.cgbak", time.Now().Format("20060102-150405")),
		Filters:         []runtime.FileFilter{{DisplayName: "PageDrill Backup (*.cgbak)", Pattern: "*.cgbak"}},
	})
	if err != nil || path == "" {
		return path, err
	}
	return path, a.core.ExportBackup(a.ctx, path)
}

func (a *App) ImportBackup() (domain.BackupImportResult, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "选择 PageDrill 备份",
		Filters: []runtime.FileFilter{{DisplayName: "PageDrill Backup (*.cgbak)", Pattern: "*.cgbak"}},
	})
	if err != nil || path == "" {
		return domain.BackupImportResult{}, err
	}
	pending, err := a.core.StageBackupRestore(path)
	return domain.BackupImportResult{PendingPath: pending, RestartRequired: err == nil}, err
}

func (a *App) Quit() { runtime.Quit(a.ctx) }

func (a *App) StartDiagnostic(sessionID, titleID string) (domain.DiagnosticSession, error) {
	return a.core.StartDiagnostic(a.ctx, sessionID, titleID)
}
func (a *App) QueueDiagnostic(input domain.StartDiagnosticInput) (domain.JobRef, error) {
	return a.core.QueueDiagnostic(a.ctx, input)
}
func (a *App) SubmitResponse(input domain.SubmitResponseInput) (domain.ResponseResult, error) {
	return a.core.SubmitResponse(a.ctx, input)
}
func (a *App) GenerateCourse(input domain.GenerateCourseInput) (domain.CourseRecord, error) {
	return a.core.GenerateCourse(a.ctx, input)
}
func (a *App) QueueCourse(input domain.GenerateCourseInput) (domain.JobRef, error) {
	return a.core.QueueCourse(a.ctx, input)
}
func (a *App) GetCourse(id string) (domain.CourseRecord, error) { return a.core.GetCourse(a.ctx, id) }
func (a *App) ListCourses() ([]domain.CourseRecord, error)      { return a.core.ListCourses(a.ctx) }
func (a *App) CompletePage(courseID, pageID string) (domain.CompletePageResult, error) {
	return a.core.CompletePage(a.ctx, courseID, pageID)
}
func (a *App) StartPractice(courseID, pageID string) (domain.PracticeSession, error) {
	return a.core.StartPractice(a.ctx, courseID, pageID)
}
func (a *App) QueuePractice(input domain.StartPracticeInput) (domain.JobRef, error) {
	return a.core.QueuePractice(a.ctx, input)
}
func (a *App) SubmitPractice(input domain.SubmitPracticeInput) (domain.PracticeResult, error) {
	return a.core.SubmitPractice(a.ctx, input)
}
func (a *App) OpenDocument(id string) error {
	path, err := a.core.DocumentPath(a.ctx, id)
	if err != nil {
		return err
	}
	return browser.OpenFile(path)
}
func (a *App) OpenCoursePPTX(id string) error {
	path, err := a.core.CoursePPTXPath(a.ctx, id)
	if err != nil {
		return err
	}
	return browser.OpenFile(path)
}
