select o.id, c.name, o.placed_at
from orders o
join customers c on c.id = o.customer_id
where o.status = 'open'
order by o.placed_at;
