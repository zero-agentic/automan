package ui

// Tasks and Datasets are the batch tasks' two pages, the sidebar's rows above
// Activity: Tasks lists the jobs Automan's own agent runs over a table of
// rows (jobs.go), and starts one (newjob.go); Datasets keeps the tables
// (datasets.go).

// batch reports whether the runner keeps datasets and templates, so that the
// sidebar offers Tasks and Datasets.
func (a *app) batch() bool {
	p := a.opt.Pilot
	return p != nil && p.Datasets() != nil && p.Templates() != nil
}
