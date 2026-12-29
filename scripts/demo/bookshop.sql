-- An invented bookshop, to try nvsql on and to take pictures of. For a throwaway
-- server only: it replaces the database bookshop, and demo needs no password.
drop database if exists bookshop;
create database bookshop character set utf8mb4;
use bookshop;
create user if not exists demo identified by '';
grant all on bookshop.* to demo;
set session cte_max_recursion_depth = 100000;

create table authors (
  id int unsigned primary key auto_increment,
  name varchar(80) not null,
  born smallint not null,
  country varchar(40) not null
);

create table books (
  id int unsigned primary key auto_increment,
  author_id int unsigned not null,
  title varchar(120) not null,
  year smallint not null,
  price decimal(6, 2) not null,
  stock int not null default 0,
  unique key title (title),
  foreign key (author_id) references authors (id) on delete cascade
);

create table customers (
  id int unsigned primary key auto_increment,
  name varchar(80) not null,
  email varchar(120) not null,
  city varchar(60),
  preferences json,
  joined_on date not null,
  unique key email (email)
);

create table orders (
  id int unsigned primary key auto_increment,
  customer_id int unsigned not null,
  status enum('open', 'paid', 'shipped', 'delivered', 'returned') not null,
  placed_at datetime not null,
  remark text,
  foreign key (customer_id) references customers (id)
);

create table order_items (
  order_id int unsigned not null,
  book_id int unsigned not null,
  quantity tinyint unsigned not null,
  price decimal(6, 2) not null,
  primary key (order_id, book_id),
  foreign key (order_id) references orders (id) on delete cascade,
  foreign key (book_id) references books (id)
);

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
insert into customers (name, email, city, preferences, joined_on)
with recursive n (i) as (select 1 union all select i + 1 from n where i < 2400),
people as (
  select i,
    elt(1 + crc32(concat('first', i)) % 16, 'Ada', 'Bruno', 'Chiara', 'Daniel', 'Elif', 'Femi', 'Grace', 'Hana', 'Ivo', 'Jonas', 'Keiko', 'Lena', 'Mateo', 'Noor', 'Olga', 'Priya') as first,
    elt(1 + crc32(concat('last', i)) % 16, 'Almeida', 'Becker', 'Costa', 'Dubois', 'Eriksen', 'Fischer', 'García', 'Haddad', 'Ito', 'Jansen', 'Kowalski', 'Lindqvist', 'Moreau', 'Novak', 'Okafor', 'Rossi') as last
  from n
)
select concat(first, ' ', last),
  concat(lower(first), '.', i, '@example.com'),
  elt(1 + crc32(concat('city', i)) % 9, 'Lisbon', 'Berlin', 'Milan', 'Lyon', 'Oslo', 'Kyoto', 'Lagos', 'Kraków', null),
  json_object(
    'newsletter', if(crc32(concat('news', i)) % 3 = 0, cast('true' as json), cast('false' as json)),
    'language', elt(1 + i % 4, 'en', 'de', 'fr', 'ja'),
    'genres', json_array(elt(1 + i % 3, 'gothic', 'adventure', 'satire'), elt(1 + i % 2, 'classics', 'short stories')),
    'delivery', json_object('gift_wrap', cast('false' as json), 'leave_with', elt(1 + i % 2, 'neighbour', 'front desk'))
  ),
  date_add('2023-01-02', interval crc32(concat('joined', i)) % 1000 day)
from people;

insert into orders (customer_id, status, placed_at, remark)
with recursive n (i) as (select 1 union all select i + 1 from n where i < 18240)
select 1 + crc32(concat('customer', i)) % 2400,
  if(i > 17900, elt(1 + i % 3, 'open', 'paid', 'shipped'), if(crc32(concat('status', i)) % 25 = 0, 'returned', 'delivered')),
  date_add('2024-01-01 07:12:00', interval i * 57 + crc32(concat('minute', i)) % 40 minute),
  if(i % 11 = 0, 'Please ring twice. If nobody opens, the bakery next door takes parcels until six.', null)
from n;

insert ignore into order_items (order_id, book_id, quantity, price)
select o.id, b.id, 1 + crc32(concat(o.id, 'quantity', b.id)) % 3, b.price
from orders o
join (select 1 as line union all select 2 union all select 3) l on l.line <= 1 + o.id % 3
join books b on b.id = 1 + crc32(concat(o.id, 'book', l.line)) % 28;

create view bestsellers as
select b.title, sum(i.quantity) as sold
from order_items i join books b on b.id = i.book_id
group by b.id order by sold desc;

create trigger take_from_stock after insert on order_items for each row
update books set stock = stock - new.quantity where id = new.book_id;

create procedure restock (in book int unsigned, in copies int)
update books set stock = stock + copies where id = book;

create event forget_open_orders on schedule every 1 day disable do
delete from orders where status = 'open' and placed_at < now() - interval 90 day;

analyze table authors, books, customers, orders, order_items;
