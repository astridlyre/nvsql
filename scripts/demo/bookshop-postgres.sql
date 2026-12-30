-- The bookshop of bookshop.sql for PostgreSQL. demo.sh runs this in an empty database.
create type order_status as enum ('open', 'paid', 'shipped', 'delivered', 'returned');

create table authors (
  id integer generated always as identity primary key,
  name varchar(80) not null,
  born smallint not null,
  country varchar(40) not null
);

create table books (
  id integer generated always as identity primary key,
  author_id integer not null references authors on delete cascade,
  title varchar(120) not null unique,
  year smallint not null,
  price numeric(6, 2) not null,
  stock integer not null default 0
);
create index books_author_id on books (author_id);

create table customers (
  id integer generated always as identity primary key,
  name varchar(80) not null,
  email varchar(120) not null unique,
  city varchar(60),
  preferences jsonb,
  joined_on date not null
);

create table orders (
  id integer generated always as identity primary key,
  customer_id integer not null references customers,
  status order_status not null,
  placed_at timestamp not null,
  remark text
);
create index orders_customer_id on orders (customer_id);
create index orders_open on orders (placed_at) where status = 'open';

create table order_items (
  order_id integer not null references orders on delete cascade,
  book_id integer not null references books,
  quantity smallint not null check (quantity > 0),
  price numeric(6, 2) not null,
  primary key (order_id, book_id)
);
create index order_items_book_id on order_items (book_id);

insert into authors (name, born, country) values
  ('Jane Austen', 1775, 'England'), ('Mary Shelley', 1797, 'England'), ('Charlotte Brontë', 1816, 'England'),
  ('Herman Melville', 1819, 'United States'), ('Fyodor Dostoevsky', 1821, 'Russia'), ('Jules Verne', 1828, 'France'),
  ('Leo Tolstoy', 1828, 'Russia'), ('Bram Stoker', 1847, 'Ireland'), ('Selma Lagerlöf', 1858, 'Sweden'),
  ('Natsume Sōseki', 1867, 'Japan'), ('Virginia Woolf', 1882, 'England'), ('Franz Kafka', 1883, 'Bohemia');

insert into books (author_id, title, year, price, stock) values
  (1, 'Pride and Prejudice', 1813, 9.90, 412), (1, 'Emma', 1815, 8.50, 187), (1, 'Persuasion', 1817, 8.90, 64),
  (2, 'Frankenstein', 1818, 7.95, 350), (2, 'The Last Man', 1826, 11.40, 18), (3, 'Jane Eyre', 1847, 10.20, 276),
  (3, 'Villette', 1853, 9.80, 41), (4, 'Moby-Dick', 1851, 14.50, 133), (4, 'Bartleby, the Scrivener', 1853, 5.90, 92),
  (5, 'Crime and Punishment', 1866, 13.90, 241), (5, 'The Idiot', 1869, 14.20, 77), (5, 'The Brothers Karamazov', 1880, 16.80, 119),
  (6, 'Around the World in Eighty Days', 1872, 8.20, 305), (6, 'Twenty Thousand Leagues Under the Seas', 1870, 9.60, 198),
  (7, 'War and Peace', 1869, 19.90, 88), (7, 'Anna Karenina', 1878, 15.40, 164), (8, 'Dracula', 1897, 8.80, 389),
  (9, 'The Wonderful Adventures of Nils', 1906, 12.30, 56), (9, 'Gösta Berling''s Saga', 1891, 11.10, 23),
  (10, 'I Am a Cat', 1905, 13.20, 101), (10, 'Kokoro', 1914, 10.70, 143), (10, 'Botchan', 1906, 8.40, 72),
  (11, 'Mrs Dalloway', 1925, 9.30, 215), (11, 'To the Lighthouse', 1927, 9.70, 174), (11, 'Orlando', 1928, 9.10, 58),
  (12, 'The Metamorphosis', 1915, 6.50, 420), (12, 'The Trial', 1925, 10.90, 207), (12, 'The Castle', 1926, 11.60, 66);

-- The numbers only look random: every copy of this database is the same.
create function pg_temp.pick(seed text, among integer) returns integer language sql immutable
as $$ select ('x' || substr(md5(seed), 1, 7))::bit(28)::integer % among $$;

insert into customers (name, email, city, preferences, joined_on)
select first || ' ' || last,
  lower(first) || '.' || i || '@example.com',
  (array['Lisbon', 'Berlin', 'Milan', 'Lyon', 'Oslo', 'Kyoto', 'Lagos', 'Kraków', null])[1 + pg_temp.pick('city' || i, 9)],
  jsonb_build_object(
    'newsletter', pg_temp.pick('news' || i, 3) = 0,
    'language', (array['en', 'de', 'fr', 'ja'])[1 + i % 4],
    'genres', jsonb_build_array((array['gothic', 'adventure', 'satire'])[1 + i % 3], (array['classics', 'short stories'])[1 + i % 2]),
    'delivery', jsonb_build_object('gift_wrap', false, 'leave_with', (array['neighbour', 'front desk'])[1 + i % 2])
  ),
  date '2023-01-02' + pg_temp.pick('joined' || i, 1000)
from (
  select i,
    (array['Ada', 'Bruno', 'Chiara', 'Daniel', 'Elif', 'Femi', 'Grace', 'Hana', 'Ivo', 'Jonas', 'Keiko', 'Lena', 'Mateo', 'Noor', 'Olga', 'Priya'])[1 + pg_temp.pick('first' || i, 16)] as first,
    (array['Almeida', 'Becker', 'Costa', 'Dubois', 'Eriksen', 'Fischer', 'García', 'Haddad', 'Ito', 'Jansen', 'Kowalski', 'Lindqvist', 'Moreau', 'Novak', 'Okafor', 'Rossi'])[1 + pg_temp.pick('last' || i, 16)] as last
  from generate_series(1, 2400) i
) people
order by i;

insert into orders (customer_id, status, placed_at, remark)
select 1 + pg_temp.pick('customer' || i, 2400),
  case
    when i > 17900 then (array['open', 'paid', 'shipped'])[1 + i % 3]
    when pg_temp.pick('status' || i, 25) = 0 then 'returned'
    else 'delivered'
  end::order_status,
  timestamp '2024-01-01 07:12:00' + (i * 57 + pg_temp.pick('minute' || i, 40)) * interval '1 minute',
  case when i % 11 = 0 then 'Please ring twice. If nobody opens, the bakery next door takes parcels until six.' end
from generate_series(1, 18240) i
order by i;

insert into order_items (order_id, book_id, quantity, price)
select o.id, b.id, 1 + pg_temp.pick(o.id || 'quantity' || b.id, 3), b.price
from orders o
join generate_series(1, 3) line on line <= 1 + o.id % 3
join books b on b.id = 1 + pg_temp.pick(o.id || 'book' || line, 28)
on conflict do nothing;

create view bestsellers as
select b.title, sum(i.quantity) as sold
from order_items i join books b on b.id = i.book_id
group by b.id order by sold desc;

create materialized view sales_per_year as
select extract(year from o.placed_at) as year, sum(i.quantity * i.price) as revenue
from orders o join order_items i on i.order_id = o.id
group by 1 order by 1;

create function sell() returns trigger language plpgsql as $$
begin
  update books set stock = stock - new.quantity where id = new.book_id;
  return new;
end
$$;

create trigger take_from_stock after insert on order_items for each row execute function sell();

create procedure restock (book integer, copies integer) language sql as $$
  update books set stock = stock + copies where id = book;
$$;

comment on table orders is 'Forgotten ones are deleted after 90 days';

analyze authors, books, customers, orders, order_items, sales_per_year;
