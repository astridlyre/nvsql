select extract(year from placed_at) as year, extract(month from placed_at) as month, count(*) as orders
from orders
group by year, month
order by year, month;
