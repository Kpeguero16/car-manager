package web

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"time"

	"garage/internal/records"
)

const exportPath = "/export"

// vehiclePrintout is one of the two printouts of a vehicle's jobs that the
// Export tab shows. Its value is the "printout" field that picks it.
type vehiclePrintout string

const (
	serviceHistory vehiclePrintout = "service-history"
	myRecords      vehiclePrintout = "my-records"
)

// Name is the printout's name on its button.
func (p vehiclePrintout) Name() string {
	if p == myRecords {
		return "My records"
	}
	return "Service history"
}

// pickedPrintout is the printout that the "printout" field names. Any value
// but My records' picks the service history.
func pickedPrintout(value string) vehiclePrintout {
	if vehiclePrintout(value) == myRecords {
		return myRecords
	}
	return serviceHistory
}

// addExport parses the Export tab and adds its route. The customer receipt
// is a screen of the "Vehicles & jobs" tab, so vehicles.go parses it and
// jobRoutes adds its routes.
func (s *Server) addExport() error {
	t, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/shell.html", "templates/print.html", "templates/export.html")
	if err != nil {
		return err
	}
	s.pages["export"] = t
	s.mux.Handle("GET "+exportPath, s.signedIn(http.HandlerFunc(s.exportPage)))
	return nil
}

// exportPage is the Export tab: the "Vehicle" picker, and under it the
// picked vehicle's service history or My records.
type exportPage struct {
	shellPage
	// Customers are the vehicles the picker offers, by customer, archived
	// ones included.
	Customers []records.Customer
	// Sheet is the printout of the picked vehicle. It is nil when there
	// are no vehicles.
	Sheet *vehicleSheet
}

// Printouts are the Export bar's printout buttons, in order.
func (exportPage) Printouts() []vehiclePrintout {
	return []vehiclePrintout{serviceHistory, myRecords}
}

// vehicleSheet is a printout of one vehicle's jobs: the service history or
// My records.
type vehicleSheet struct {
	Vehicle  records.Vehicle
	Printout vehiclePrintout
	// By is the name on printouts, and Prepared is today.
	By       string
	Prepared time.Time
	// Jobs are the vehicle's jobs, oldest first, with their totals and the
	// latest odometer.
	Jobs                 records.JobList
	IncludePartsReceipts bool
	PartsReceipts        []jobPartsReceiptsOnSheet
}

// Mine is true when the sheet is My records, which only the mechanic sees.
func (v vehicleSheet) Mine() bool { return v.Printout == myRecords }

// Span is the line that ends the sheet: the number of jobs and the months
// they cover.
func (v vehicleSheet) Span() string {
	jobs := v.Jobs.Jobs
	if len(jobs) == 0 {
		return "No jobs yet."
	}
	count := fmt.Sprintf("%d jobs", len(jobs))
	if len(jobs) == 1 {
		count = "1 job"
	}
	first, last := jobs[0].Date.Format("Jan 2006"), jobs[len(jobs)-1].Date.Format("Jan 2006")
	if first == last {
		return count + ", " + first + "."
	}
	return count + ", " + first + " to " + last + "."
}

// jobPartsReceiptsOnSheet holds the parts receipts that print under one job.
type jobPartsReceiptsOnSheet struct {
	Job           records.Job
	PartsReceipts []partsReceiptOnSheet
}

type partsReceiptOnSheet struct {
	Name         string
	Pictures     []string
	OmittedPages int
}

func partsReceiptPictures(p records.PartsReceipt) partsReceiptOnSheet {
	onSheet := partsReceiptOnSheet{Name: p.UploadedName}
	address := partsReceiptURL(p.ID)
	if p.PDFPages == 0 {
		onSheet.Pictures = []string{address}
		return onSheet
	}
	for page := 1; page <= p.PictureCount(); page++ {
		onSheet.Pictures = append(onSheet.Pictures, address+"?page="+strconv.Itoa(page))
	}
	onSheet.OmittedPages = p.PDFPages - p.PictureCount()
	return onSheet
}

// vehicleSheet loads printout p of v's jobs. It answers with an error page
// and returns false when they can't be read.
func (s *Server) vehicleSheet(w http.ResponseWriter, r *http.Request, v records.Vehicle, p vehiclePrintout, include bool) (*vehicleSheet, bool) {
	by, err := s.signin.PrintoutName(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	jobs, err := s.records.JobsOf(r.Context(), v.ID)
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	slices.Reverse(jobs.Jobs)
	sheet := &vehicleSheet{Vehicle: v, Printout: p, By: by, Prepared: s.clock.Now(), Jobs: jobs, IncludePartsReceipts: p == myRecords && include}
	if !sheet.IncludePartsReceipts {
		return sheet, true
	}

	partsReceipts, err := s.records.VehiclePartsReceipts(r.Context(), v.ID)
	if err != nil {
		s.fail(w, r, err)
		return nil, false
	}
	for _, job := range jobs.Jobs {
		if len(partsReceipts[job.Number]) == 0 {
			continue
		}
		onSheet := jobPartsReceiptsOnSheet{Job: job}
		for _, p := range partsReceipts[job.Number] {
			onSheet.PartsReceipts = append(onSheet.PartsReceipts, partsReceiptPictures(p))
		}
		sheet.PartsReceipts = append(sheet.PartsReceipts, onSheet)
	}
	return sheet, true
}

// exportPage shows the Export tab with the vehicle the address names, or
// with the first vehicle he still sees. It answers 404 when the address
// names a vehicle that does not exist.
func (s *Server) exportPage(w http.ResponseWriter, r *http.Request) {
	customers, err := s.records.Customers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page := exportPage{shellPage: shellPage{Tabs: Tabs}, Customers: customers}
	for _, tab := range Tabs {
		if tab.Path == exportPath {
			page.Tab = tab
		}
	}
	q := r.URL.Query()
	v, ok := exportVehicle(customers, q.Get("vehicle"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if v.ID != 0 {
		if page.Sheet, ok = s.vehicleSheet(w, r, v, pickedPrintout(q.Get("printout")), q.Get("parts-receipts") != "off"); !ok {
			return
		}
	}
	s.render(w, r, http.StatusOK, "export", page)
}

// exportVehicle finds the vehicle whose ID is picked. With nothing picked it
// is the picker's first vehicle that is not archived, or its first vehicle
// when every one is. It returns the zero vehicle when there are none, and
// false when picked names no vehicle.
func exportVehicle(customers []records.Customer, picked string) (records.Vehicle, bool) {
	var first, firstShown records.Vehicle
	for _, c := range customers {
		for _, v := range c.Vehicles {
			if picked != "" && picked == strconv.FormatInt(v.ID, 10) {
				return v, true
			}
			if first.ID == 0 {
				first = v
			}
			if firstShown.ID == 0 && !v.Archived {
				firstShown = v
			}
		}
	}
	switch {
	case picked != "":
		return records.Vehicle{}, false
	case firstShown.ID != 0:
		return firstShown, true
	}
	return first, true
}

// customerReceiptPage is a job's customer receipt, beside the vehicle list
// on the "Vehicles & jobs" tab. Back is the page the job's row is on, and By
// is the name on printouts.
type customerReceiptPage struct {
	shellPage
	vehicleList
	Back string
	By   string
	Job  records.VehicleJob
}

// customerReceiptPage shows the customer receipt for the job opened from its
// row. It works for a job on an archived vehicle too.
func (s *Server) customerReceiptPage(w http.ResponseWriter, r *http.Request) {
	j, ok := s.pickedJob(w, r)
	if !ok {
		return
	}
	by, err := s.signin.PrintoutName(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, ok := s.vehicleList(w, r, j.scope.vehicle, j.scope.everyVehicle())
	if !ok {
		return
	}
	s.render(w, r, http.StatusOK, "customerreceipt", customerReceiptPage{shellPage: vehiclesTab, vehicleList: list, Back: j.scope.back(), By: by, Job: j.VehicleJob})
}
