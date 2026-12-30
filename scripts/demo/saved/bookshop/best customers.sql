select c.name, sum(i.quantity * i.price) as spent
from customers c
join orders o on o.customer_id = c.id
join order_items i on i.order_id = o.id
group by c.id
order by spent desc
limit 10;
