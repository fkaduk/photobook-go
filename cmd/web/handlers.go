package main

import (
	"errors"
	"net/http"
	"strconv"

	projectmodel "photobook/internal/projects"
)

// home redirects to the latest project or the new-project form.
func (app *application) home(w http.ResponseWriter, r *http.Request) {
	projectList, err := app.projects.List()
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	if len(projectList) == 0 {
		http.Redirect(w, r, "/projects/new", http.StatusSeeOther)
		return
	}
	latestProject := projectList[len(projectList)-1]
	http.Redirect(w, r, "/projects/"+strconv.Itoa(latestProject.ID), http.StatusSeeOther)
}

// projectFromPath loads a project ID from the request path and writes failures.
func (app *application) projectFromPath(w http.ResponseWriter, r *http.Request) (projectmodel.Project, bool) {
	projectID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || projectID < 1 {
		app.clientError(w, http.StatusNotFound)
		return projectmodel.Project{}, false
	}
	project, err := app.projects.Get(projectID)
	if err != nil {
		if errors.Is(err, projectmodel.ErrNoRecord) {
			app.clientError(w, http.StatusNotFound)
		} else {
			app.serverError(w, r, err)
		}
		return projectmodel.Project{}, false
	}
	return project, true
}
