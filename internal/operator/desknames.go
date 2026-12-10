package operator

// The desk's own tools: the datasets extension's (datasets.go) and the tasks
// extension's (desktasks.go).
const (
	datasetListName    = "dataset_list"
	datasetReadName    = "dataset_read"
	datasetPreviewName = "dataset_preview"
	datasetImportName  = "dataset_import"
	datasetCreateName  = "dataset_create"
	datasetUpdateName  = "dataset_update"
	datasetColumnsName = "dataset_columns"
	datasetDeleteName  = "dataset_delete"
	datasetExportName  = "dataset_export"

	phonesListName   = "phones_list"
	taskRunName      = "task_run"
	taskStatusName   = "task_status"
	taskWaitName     = "task_wait"
	jobProposeName   = "job_propose"
	jobStatusName    = "job_status"
	jobWaitName      = "job_wait"
	jobControlName   = "job_control"
	jobStopName      = "job_stop"
	jobContinueName  = "job_continue"
	jobWriteBackName = "job_write_back"
)

// datasetToolNames are the datasets extension's tools.
var datasetToolNames = []string{datasetListName, datasetReadName, datasetPreviewName, datasetImportName, datasetCreateName,
	datasetUpdateName, datasetColumnsName, datasetDeleteName, datasetExportName}

// tasksToolNames are the tasks extension's tools.
var tasksToolNames = []string{phonesListName, taskRunName, taskStatusName, taskWaitName, jobProposeName, jobStatusName,
	jobWaitName, jobControlName, jobStopName, jobContinueName, jobWriteBackName}
