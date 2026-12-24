// Package shipping holds where and how orders ship: the governorate list
// (shared by customer addresses), per-governorate delivery fees and atelier
// pickup.
package shipping

// Governorate is one of Egypt's 27 governorates.
type Governorate string

const (
	Alexandria   Governorate = "ALEXANDRIA"
	Aswan        Governorate = "ASWAN"
	Asyut        Governorate = "ASYUT"
	Beheira      Governorate = "BEHEIRA"
	BeniSuef     Governorate = "BENI_SUEF"
	Cairo        Governorate = "CAIRO"
	Dakahlia     Governorate = "DAKAHLIA"
	Damietta     Governorate = "DAMIETTA"
	Faiyum       Governorate = "FAIYUM"
	Gharbia      Governorate = "GHARBIA"
	Giza         Governorate = "GIZA"
	Ismailia     Governorate = "ISMAILIA"
	KafrElSheikh Governorate = "KAFR_EL_SHEIKH"
	Luxor        Governorate = "LUXOR"
	Matrouh      Governorate = "MATROUH"
	Minya        Governorate = "MINYA"
	Monufia      Governorate = "MONUFIA"
	NewValley    Governorate = "NEW_VALLEY"
	NorthSinai   Governorate = "NORTH_SINAI"
	PortSaid     Governorate = "PORT_SAID"
	Qalyubia     Governorate = "QALYUBIA"
	Qena         Governorate = "QENA"
	RedSea       Governorate = "RED_SEA"
	Sharqia      Governorate = "SHARQIA"
	Sohag        Governorate = "SOHAG"
	SouthSinai   Governorate = "SOUTH_SINAI"
	Suez         Governorate = "SUEZ"
)

var governorateNames = map[Governorate]string{
	Alexandria:   "Alexandria",
	Aswan:        "Aswan",
	Asyut:        "Asyut",
	Beheira:      "Beheira",
	BeniSuef:     "Beni Suef",
	Cairo:        "Cairo",
	Dakahlia:     "Dakahlia",
	Damietta:     "Damietta",
	Faiyum:       "Faiyum",
	Gharbia:      "Gharbia",
	Giza:         "Giza",
	Ismailia:     "Ismailia",
	KafrElSheikh: "Kafr El Sheikh",
	Luxor:        "Luxor",
	Matrouh:      "Matrouh",
	Minya:        "Minya",
	Monufia:      "Monufia",
	NewValley:    "New Valley",
	NorthSinai:   "North Sinai",
	PortSaid:     "Port Said",
	Qalyubia:     "Qalyubia",
	Qena:         "Qena",
	RedSea:       "Red Sea",
	Sharqia:      "Sharqia",
	Sohag:        "Sohag",
	SouthSinai:   "South Sinai",
	Suez:         "Suez",
}

// Governorates lists every governorate, alphabetically.
func Governorates() []Governorate {
	return []Governorate{
		Alexandria, Aswan, Asyut, Beheira, BeniSuef, Cairo, Dakahlia, Damietta,
		Faiyum, Gharbia, Giza, Ismailia, KafrElSheikh, Luxor, Matrouh, Minya,
		Monufia, NewValley, NorthSinai, PortSaid, Qalyubia, Qena, RedSea,
		Sharqia, Sohag, SouthSinai, Suez,
	}
}

func (g Governorate) String() string { return string(g) }

// View is the governorate's display name ("" for unknown values).
func (g Governorate) View() string { return governorateNames[g] }

func (g Governorate) IsValid() bool {
	_, ok := governorateNames[g]
	return ok
}

// Method is how an order reaches the customer.
type Method string

const (
	// Delivery ships to the customer's address for the governorate's fee.
	Delivery Method = "DELIVERY"
	// Pickup is a free pickup from the atelier.
	Pickup Method = "PICKUP"
)

func (m Method) View() string {
	return map[Method]string{
		Delivery: "Delivery",
		Pickup:   "Atelier pickup",
	}[m]
}

func (m Method) IsValid() bool {
	return m == Delivery || m == Pickup
}
