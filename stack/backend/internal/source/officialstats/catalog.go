package officialstats

import (
	"maps"
	"slices"
)

// france is the country of the debates.
const france = "France"

// officialIndicator is a figure that Eurostat publishes every year.
type officialIndicator struct {
	dataset string
	// key gives the value of each dimension of the dataset, separated by dots, in the
	// dataset's own order. The country comes last and is left empty, to read them all.
	key string
	// note tells the verifier what the figures measure and how to read them.
	note string
}

// indicators are the figures a claim can be checked against. The claim-type
// classifier reads their names to choose one, so a name says exactly what is measured.
//
// Every dataset and key was checked against the live API in December 2026. Where
// Eurostat offers several definitions, the one closest to INSEE's is used, because
// debates quote INSEE's figures.
var indicators = map[string]officialIndicator{
	"taux de chômage": {
		dataset: "une_rt_a",
		// yearly, aged 15-74, % of the active population, both sexes
		key:  "A.Y15-74.PC_ACT.T.",
		note: "Moyenne annuelle, en % de la population active de 15 à 74 ans.",
	},
	"taux de chômage des 15-24 ans": {
		dataset: "une_rt_a",
		// yearly, aged 15-24, % of the active population, both sexes
		key:  "A.Y15-24.PC_ACT.T.",
		note: "Moyenne annuelle, en % de la population active de cet âge.",
	},
	"taux d'emploi des 15-64 ans": {
		dataset: "lfsi_emp_a",
		// yearly, employment, both sexes, aged 15-64, % of the population
		key:  "A.EMP_LFS.T.Y15-64.PC_POP.",
		note: "Moyenne annuelle, en % de la population de cet âge.",
	},
	"inflation en moyenne annuelle": {
		dataset: "prc_hicp_ainr",
		// yearly, average rate of change, all goods and services
		key:  "A.RCH_A_AVG.TOTAL.",
		note: "En %. Indice harmonisé européen : celui de l'INSEE peut être plus bas de plusieurs dixièmes de point.",
	},
	"croissance annuelle du PIB": {
		dataset: "nama_10_gdp",
		// yearly, % change in volume, GDP
		key:  "A.CLV_PCH_PRE.B1GQ.",
		note: "En volume, en % par rapport à l'année précédente.",
	},
	"dette publique en % du PIB": {
		dataset: "gov_10dd_edpt1",
		// yearly, % of GDP, general government, gross debt
		key:  "A.PC_GDP.S13.GD.",
		note: "Dette brute de toutes les administrations publiques, à la fin de l'année.",
	},
	"déficit public en % du PIB": {
		dataset: "gov_10dd_edpt1",
		// yearly, % of GDP, general government, balance
		key:  "A.PC_GDP.S13.B9.",
		note: "Solde annuel de toutes les administrations publiques : un déficit est négatif, un excédent positif.",
	},
	"dépenses publiques en % du PIB": {
		dataset: "gov_10a_main",
		// yearly, % of GDP, general government, total expenditure
		key:  "A.PC_GDP.S13.TE.",
		note: "Dépenses annuelles de toutes les administrations publiques.",
	},
	"prélèvements obligatoires en % du PIB": {
		dataset: "gov_10a_taxag",
		// yearly, % of GDP, general government and EU institutions, taxes and social
		// contributions less those that will never be collected
		key:  "A.PC_GDP.S13_S212.D2_D5_D91_D61_M_D611V_D612_M_M_D613V_D614_M_D995.",
		note: "Impôts et cotisations sociales effectivement perçus dans l'année, y compris ceux versés à l'Union européenne.",
	},
	"taux de pauvreté": {
		dataset: "ilc_li02",
		// yearly, median income, %, below 60 % of it, both sexes, all ages
		key: "A.MED_EI.PC.B_60.T.TOTAL.",
		note: "En % de la population, sous 60 % du revenu médian. " +
			"Chaque année est celle de l'enquête, qui porte sur les revenus de l'année précédente ; " +
			"l'INSEE date son taux de l'année des revenus et le mesure autrement.",
	},
	"part des énergies renouvelables": {
		dataset: "nrg_ind_ren",
		// yearly, renewables, %
		key:  "A.REN.PC.",
		note: "Par an, en % de la consommation finale brute d'énergie.",
	},
	"premières demandes d'asile": {
		dataset: "migr_asyappctza",
		// yearly, all citizenships, first applicants, both sexes, persons, all ages
		key:  "A.TOTAL.FRST.T.PER.TOTAL.",
		note: "Nombre de personnes par an, mineurs compris.",
	},
	"premiers titres de séjour délivrés": {
		dataset: "migr_resfirst",
		// yearly, all reasons, all citizenships, all durations, persons
		key:  "A.TOTAL.TOTAL.TOTAL.PER.",
		note: "Nombre par an, tous motifs et toutes durées.",
	},
	"indice de fécondité": {
		dataset: "demo_find",
		// yearly, total fertility rate
		key:  "A.TOTFERRT.",
		note: "Nombre d'enfants par femme, par an.",
	},
	"homicides pour 100 000 habitants": {
		dataset: "crim_off_cat",
		// yearly, intentional homicide, per 100 000 inhabitants
		key:  "A.ICCS0101.P_HTHAB.",
		note: "Homicides volontaires enregistrés par la police, par an.",
	},
}

// countryNames names the countries a claim can be checked for, by the code Eurostat uses.
var countryNames = map[string]string{
	"FR":        france,
	"DE":        "Allemagne",
	"IT":        "Italie",
	"ES":        "Espagne",
	"PT":        "Portugal",
	"BE":        "Belgique",
	"NL":        "Pays-Bas",
	"EL":        "Grèce",
	"PL":        "Pologne",
	"SE":        "Suède",
	"DK":        "Danemark",
	"EU27_2020": "Union européenne",
}

// Indicators lists the names that source.HintIndicator accepts.
func Indicators() []string { return slices.Sorted(maps.Keys(indicators)) }

// Countries lists the names that source.HintCountry accepts.
func Countries() []string { return slices.Sorted(maps.Values(countryNames)) }
