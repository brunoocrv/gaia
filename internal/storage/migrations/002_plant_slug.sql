-- plants.name is what people read; plants.slug is the key and is never shown.
ALTER TABLE plants RENAME COLUMN id TO slug;
ALTER TABLE cares RENAME COLUMN plant_id TO plant_slug;

UPDATE plants SET name = 'Espada de São Jorge' WHERE name = 'Espada-de-são-jorge';
UPDATE plants SET name = REPLACE(name, '-', ' ') WHERE name LIKE '%-%';
