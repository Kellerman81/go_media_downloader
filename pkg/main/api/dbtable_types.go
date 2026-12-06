package api

// TableInfo holds information about database tables.
type TableInfo struct {
	Name      string           `json:"name"`
	Columns   []ColumnInfo     `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	RowsTyped any              `json:"rowsTyped"`
	DeleteURL string           `json:"deleteURL"`
}

// ColumnInfo holds information about table columns.
type ColumnInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	DisplayName string `json:"displayName"`
}

// ConfigSection represents a configuration section for display.
type ConfigSection struct {
	Name string         `json:"name"`
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// DataTablesResponse is the AJAX response structure for DataTables.
type DataTablesResponse struct {
	Echo                int        `json:"draw"`
	TotalRecords        int        `json:"recordsTotal"`
	TotalDisplayRecords int        `json:"recordsFiltered"`
	Data                [][]string `json:"data"`
}
