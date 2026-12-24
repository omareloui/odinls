package views

// Brand constants. Change the name here and every page, title and email
// follows.
const (
	BrandName       = "Phryx"
	BrandDescriptor = "Leather Atelier"
	BrandTagline    = "Stitched by hand"
	BrandDomain     = "byphryx.com"
	BrandHandle     = "@byphryx"

	BrandURL          = "https://" + BrandDomain
	BrandInstagramURL = "https://www.instagram.com/byphryx/"
)

// dashTitle is the browser title of a dashboard page.
func dashTitle(s string) string { return s + " | " + BrandName }
