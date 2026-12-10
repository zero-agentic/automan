package operator

// The tools of the datasets extension (datasets.go), the subagent extension
// (subagent.go) and the jobs extension (jobtools.go).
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

	phonesListName     = "phones_list"
	subagentName       = "subagent"
	subagentStatusName = "subagent_status"
	subagentWaitName   = "subagent_wait"
	subagentSteerName  = "subagent_steer"
	subagentCancelName = "subagent_cancel"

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

// subagentToolNames are the subagent extension's tools.
var subagentToolNames = []string{phonesListName, subagentName, subagentStatusName, subagentWaitName, subagentSteerName, subagentCancelName}

// jobToolNames are the jobs extension's tools.
var jobToolNames = []string{jobProposeName, jobStatusName, jobWaitName, jobControlName, jobStopName, jobContinueName, jobWriteBackName}
