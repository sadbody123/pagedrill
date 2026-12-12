export interface AppError { code: string; message: string; recoverable: boolean; action?: string }
export interface Library { id: string; name: string; description: string; origin: 'local'|'catalog'; language: string; cloud_processing_allowed: boolean; document_count: number; unit_count: number; status: string; created_at: string }
export interface Job { id: string; kind: string; status: 'queued'|'running'|'blocked'|'failed'|'completed'|'cancelled'; stage: string; progress: number; error?: AppError }
export interface JobRef { id:string; status:string }
export interface Concept { id: string; name: string; description: string; prerequisites: string[]; probability: number; evidence_count: number; state: 'mastered'|'review'|'learn'; forced: boolean }
export interface LearningMap { concepts: Concept[]; mastered_ratio: number; mode: string; skipped_pages: number; estimated_minutes: number }
export interface BootstrapState { app_name: string; version: string; data_directory: string; model_ready: boolean; model_label: string; libraries: Library[]; active_jobs: Job[]; recent_jobs: Job[]; migration: {status:string;message?:string}; learning_map: LearningMap }
export interface TitleCandidate { id:string; title:string; score:number; reason:string }
export interface DiscoverySession { id:string; goal:string; library_id:string; status:string; titles:TitleCandidate[]; concepts:Concept[]; created_at:string }
export interface DiscoverySummary { id:string; goal:string; status:string; created_at:string }
export interface DiscoveryProgress { session:DiscoverySession; selected_title_id:string; duration_minutes:number; diagnostic?:DiagnosticSession; course_id?:string }
export type Settings = import('./generated').domainSettings;
export interface UpdateInfo { current_version:string; latest_version:string; available:boolean; release_url:string; published_at:string }
export interface JobEvent { id:string;status?:Job['status'];stage?:string;progress?:number;result?:unknown;error?:AppError }
export interface EvidenceRef { document_id:string; content_unit_id:string; document_title:string; heading:string; locator:Record<string,unknown>; excerpt:string; body?:string; excerpt_hash:string; asset_path?:string; score:number }
export type AssessmentItemType = 'single_choice'|'multiple_choice'|'true_false'|'numeric'|'short_answer';
export interface DiagnosticItem { id:string; item_type:AssessmentItemType; stem:string; options?:string[]; concept_ids:string[]; difficulty:number; evidence_refs:EvidenceRef[] }
export interface DiagnosticSession { id:string; session_id:string; status:string; items:DiagnosticItem[]; created_at:string; answered_item_ids:string[]; pending_item_ids:string[] }
export interface ResponseResult { grade:{item_id:string;correct:boolean;score:number;confidence:number;updates_bkt:boolean;explanation?:string}; mastery:LearningMap; diagnostic_complete:boolean }
export interface CoursePage { id:string; order_index:number; title:string; bullets:string[]; concept_ids:string[]; evidence_refs:EvidenceRef[]; route_state:'selected'|'skipped'; completed:boolean }
export interface CourseRecord { id:string; title:string; status:string; plan_revision:number; mode:string; pages:CoursePage[]; pptx_path:string; created_at:string }
export interface CompletePageResult { course:CourseRecord; route_revised:boolean; pptx_stale:boolean; warning?:string }
export interface PracticeSession { id:string; course_id:string; page_id:string; status:string; items:DiagnosticItem[]; created_at:string }
export interface PracticeResult { grade:{item_id:string;correct:boolean;score:number;confidence:number;updates_bkt:boolean;explanation?:string}; mastery:LearningMap }
