CREATE TABLE users (id INT64 PRIMARY KEY, name STRING);
INSERT INTO users VALUES (1,'Ada'),(2,'Bob; Jr');
CREATE INDEX by_name ON users (name);
SELECT name FROM users WHERE name = 'Bob; Jr';
UPDATE users SET name = 'O''Brien' WHERE id = 1;
SELECT name FROM users WHERE id = 1;
DELETE FROM users WHERE id = 2;
.tables
.quit
