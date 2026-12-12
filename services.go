package main

import (
	"context"

	"github.com/sadbody123/pagedrill/internal/domain"
)

type Library struct{ app *App }

func (s *Library) List() ([]domain.Library, error) { return s.app.core.ListLibraries(s.app.ctx) }
func (s *Library) Create(input domain.CreateLibraryInput) (domain.Library, error) {
	return s.app.core.CreateLibrary(s.app.ctx, input)
}
func (s *Library) SetCloudProcessing(id string, allowed bool) (domain.Library, error) {
	return s.app.core.SetLibraryCloudProcessing(s.app.ctx, id, allowed)
}
func (s *Library) Choose() ([]string, error)     { return s.app.ChooseSources() }
func (s *Library) ChooseFolder() (string, error) { return s.app.ChooseSourceFolder() }
func (s *Library) Import(input domain.ImportSourcesInput) (domain.JobRef, error) {
	return s.app.core.ImportSources(s.app.ctx, input)
}
func (s *Library) SyncCatalog(input domain.CatalogSyncInput) (domain.JobRef, error) {
	return s.app.core.SyncCatalog(s.app.ctx, input)
}

type Discovery struct{ app *App }

func (s *Discovery) Start(input domain.DiscoveryInput) (domain.DiscoverySession, error) {
	return s.app.core.StartDiscovery(s.app.ctx, input)
}
func (s *Discovery) Queue(input domain.DiscoveryInput) (domain.JobRef, error) {
	return s.app.core.QueueDiscovery(s.app.ctx, input)
}
func (s *Discovery) Resume(id string) (domain.DiscoveryProgress, error) {
	return s.app.core.ResumeDiscovery(s.app.ctx, id)
}

type Diagnostic struct{ app *App }

func (s *Diagnostic) Start(sessionID, titleID string) (domain.DiagnosticSession, error) {
	return s.app.core.StartDiagnostic(s.app.ctx, sessionID, titleID)
}
func (s *Diagnostic) Submit(input domain.SubmitResponseInput) (domain.ResponseResult, error) {
	return s.app.core.SubmitResponse(s.app.ctx, input)
}
func (s *Diagnostic) Queue(input domain.StartDiagnosticInput) (domain.JobRef, error) {
	return s.app.core.QueueDiagnostic(s.app.ctx, input)
}

type Course struct{ app *App }

func (s *Course) Generate(input domain.GenerateCourseInput) (domain.CourseRecord, error) {
	return s.app.core.GenerateCourse(s.app.ctx, input)
}
func (s *Course) List() ([]domain.CourseRecord, error) { return s.app.core.ListCourses(s.app.ctx) }
func (s *Course) Get(id string) (domain.CourseRecord, error) {
	return s.app.core.GetCourse(s.app.ctx, id)
}
func (s *Course) Queue(input domain.GenerateCourseInput) (domain.JobRef, error) {
	return s.app.core.QueueCourse(s.app.ctx, input)
}

type Learning struct{ app *App }

func (s *Learning) Map() (domain.LearningMap, error) { return s.app.core.GetLearningMap(s.app.ctx) }
func (s *Learning) ForceConcept(id string, forced bool) error {
	return s.app.core.ForceConcept(s.app.ctx, id, forced)
}
func (s *Learning) CompletePage(courseID, pageID string) (domain.CompletePageResult, error) {
	return s.app.core.CompletePage(s.app.ctx, courseID, pageID)
}
func (s *Learning) StartPractice(courseID, pageID string) (domain.PracticeSession, error) {
	return s.app.core.StartPractice(s.app.ctx, courseID, pageID)
}
func (s *Learning) SubmitPractice(input domain.SubmitPracticeInput) (domain.PracticeResult, error) {
	return s.app.core.SubmitPractice(s.app.ctx, input)
}
func (s *Learning) QueuePractice(input domain.StartPracticeInput) (domain.JobRef, error) {
	return s.app.core.QueuePractice(s.app.ctx, input)
}

type History struct{ app *App }

func (s *History) Courses() ([]domain.CourseRecord, error) { return s.app.core.ListCourses(s.app.ctx) }
func (s *History) Discoveries() ([]domain.DiscoverySummary, error) {
	return s.app.core.ListDiscoveries(s.app.ctx)
}

type Settings struct{ app *App }

func (s *Settings) Get() (domain.Settings, error) { return s.app.core.GetSettings(s.app.ctx) }
func (s *Settings) Save(input domain.Settings) error {
	return s.app.core.SaveSettings(s.app.ctx, input)
}
func (s *Settings) SaveAPIKey(value string) error { return s.app.core.SaveAPIKey(value) }
func (s *Settings) HasAPIKey() bool               { return s.app.core.HasAPIKey() }
func (s *Settings) CheckForUpdates() (domain.UpdateInfo, error) {
	return s.app.core.CheckForUpdates(s.app.ctx)
}
func (s *Settings) OpenSourcePage() error { return s.app.OpenSourcePage() }

type Backup struct{ app *App }

func (s *Backup) Export(path string) error {
	return s.app.core.ExportBackup(context.Background(), path)
}
func (s *Backup) Import(path string) (domain.BackupImportResult, error) {
	pending, err := s.app.core.StageBackupRestore(path)
	return domain.BackupImportResult{PendingPath: pending, RestartRequired: err == nil}, err
}

func serviceBindings(app *App) []interface{} {
	return []interface{}{app, &Library{app}, &Discovery{app}, &Diagnostic{app}, &Course{app}, &Learning{app}, &History{app}, &Settings{app}, &Backup{app}}
}
