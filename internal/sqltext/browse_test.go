package sqltext

import "testing"

func TestBrowsing(t *testing.T) {
	ticks := []Quote{{Open: '\'', Close: '\''}, {Open: '`', Close: '`', Names: true}, {Open: '[', Close: ']', Names: true}}
	for _, tt := range []struct {
		quotes                       []Quote
		browse, namespace, name, sql string
	}{
		{ticks, "select * from <table>", "shop", "customers", "select * from `shop`.`customers`"},
		{ticks, "select * from <table>", "", "order", "select * from `order`"},
		{ticks, "select * from <table>", "a.b", "x`; drop table y", "select * from `a.b`.`x``; drop table y`"},
		{ticks, "table <table>", "shop", "<table>", "table `shop`.`<table>`"},
		{nil, "select * from <table>", "shop", "customers", "select * from shop.customers"},
		{ticks, "", "shop", "customers", ""},
	} {
		if got := (Syntax{Quotes: tt.quotes, Browse: tt.browse}).Browsing(tt.namespace, tt.name); got != tt.sql {
			t.Errorf("%q.%q: %q, want %q", tt.namespace, tt.name, got, tt.sql)
		}
	}
}
