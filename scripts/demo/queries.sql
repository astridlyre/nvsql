-- Whose books bring in the most?
select a.name, count(*) as orders, sum(i.quantity * i.price) as revenue
from order_items i
join books b on b.id = i.book_id
join authors a on a.id = b.author_id
group by a.id
order by revenue desc;

-- What is on its way?
select o.id, c.name, c.city, o.status, o.placed_at, o.remark
from orders o
join customers c on c.id = o.customer_id
where o.status = 'shipped'
order by o.placed_at desc;

-- A mistake, to see what that looks like
select titel, price from books where year < 1850;
