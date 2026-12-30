select date_format(placed_at, '%Y-%m') as month, count(*) as orders
from orders
group by month
order by month;
