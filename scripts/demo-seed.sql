-- Gives the demo account a fresh set of made-up data, dated around today.
-- Safe to run as often as you like: it only deletes rows belonging to the demo
-- account, and it runs in one transaction. scripts/demo-reset.sh runs it.

BEGIN;

INSERT INTO orgs (id, name) VALUES ('de300000-0000-4000-8000-000000000001', 'Demo')
    ON CONFLICT (id) DO NOTHING;
INSERT INTO users (id, email, password_hash)
    VALUES ('de300000-0000-4000-8000-000000000002', 'demo@example.com', '!')
    ON CONFLICT (id) DO NOTHING;
INSERT INTO memberships (user_id, org_id, role)
    VALUES ('de300000-0000-4000-8000-000000000002', 'de300000-0000-4000-8000-000000000001', 'member')
    ON CONFLICT (user_id, org_id) DO UPDATE SET role = 'member';

CREATE TEMP TABLE demo ON COMMIT DROP AS
    SELECT 'de300000-0000-4000-8000-000000000001'::uuid AS org,
           'de300000-0000-4000-8000-000000000002'::uuid AS usr;

DELETE FROM comments   WHERE org_id = (SELECT org FROM demo);
DELETE FROM items      WHERE org_id = (SELECT org FROM demo);
DELETE FROM projects   WHERE org_id = (SELECT org FROM demo);
DELETE FROM api_tokens WHERE org_id = (SELECT org FROM demo);

INSERT INTO projects (org_id, name, secret)
SELECT demo.org, v.name, replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '')
FROM demo, (VALUES ('Bakery orders'), ('Volunteer scheduler'), ('Trail map')) v(name);

INSERT INTO items (org_id, project_id, kind, type, status, title, body, reporter_email, reporter_name, page_url, created_at, updated_at)
SELECT p.org_id, p.id, s.kind, s.type, s.status, s.title, s.body, s.email, s.who,
       CASE WHEN s.kind = 'feedback' THEN '/orders' ELSE '' END,
       now() - s.age * interval '1 day', now() - s.age * interval '1 day'
FROM (VALUES
    ('Bakery orders',       'feedback', 'bug',   'inbox',  'Pickup time resets after adding a second loaf', 'I picked 4pm Friday and it went back to 9am.', 'nora@example.com', 'Nora Bell', 0.2),
    ('Trail map',           'feedback', 'idea',  'inbox',  'Could the map show which bridges are out?', 'We walked a mile to find the creek crossing closed.', 'theo@example.com', 'Theo Marsh', 1.1),
    ('Volunteer scheduler', 'feedback', 'other', 'inbox',  'Thank you for the reminder emails', 'Our whole team showed up this month.', 'priya@example.com', 'Priya Raman', 2),
    ('Volunteer scheduler', 'feedback', 'bug',   'todo',   'Sunday shifts show up on Saturday in the calendar', 'Sunday shifts show up on Saturday in the calendar.', 'dana@example.com', 'Dana Ortiz', 3),
    ('Bakery orders',       'task',     '',      'todo',   'Add a sold-out label to the order form', 'Show it on the item, not only at checkout.', '', '', 4),
    ('Trail map',           'task',     '',      'todo',   'Refresh trailhead parking notes', '', '', '', 6),
    ('Bakery orders',       'feedback', 'idea',  'doing',  'Let me repeat last week''s order', 'I order the same thing every week. One tap would be lovely.', 'marcus@example.com', 'Marcus Hale', 5),
    ('Volunteer scheduler', 'task',     '',      'doing',  'Move reminder emails to the evening before', '', '', '', 2.5),
    ('Trail map',           'feedback', 'bug',   'done',   'North loop distance is wrong', 'North loop says 2 miles, it is closer to 4.', 'theo@example.com', 'Theo Marsh', 8),
    ('Bakery orders',       'task',     '',      'done',   'Print tomorrow''s orders on one page', '', '', '', 10),
    ('Volunteer scheduler', 'feedback', 'bug',   'done',   'Cannot cancel a shift on my phone', 'The button does nothing.', 'priya@example.com', 'Priya Raman', 12),
    ('Trail map',           'feedback', 'idea',  'later',  'Offline map for the back country', 'There is no signal past the ridge.', 'nora@example.com', 'Nora Bell', 20),
    ('Bakery orders',       'feedback', 'idea',  'wontdo', 'Deliver to the next county', 'Would you ever deliver out here?', 'marcus@example.com', 'Marcus Hale', 25)
) s(project, kind, type, status, title, body, email, who, age)
JOIN projects p ON p.name = s.project AND p.org_id = (SELECT org FROM demo);

INSERT INTO comments (org_id, item_id, kind, from_sender, author_name, body, created_at)
SELECT i.org_id, i.id, v.kind, v.from_sender, v.who, v.body, now() - v.hours * interval '1 hour'
FROM (VALUES
    ('status', false, 'demo@example.com', 'Inbox to To do', 50),
    ('note',   false, 'demo@example.com', 'Looks like the calendar is using UTC for all-day shifts.', 40),
    ('reply',  false, '',                 'Thanks Dana, we can see it too and have it on the list.', 30),
    ('reply',  true,  'Dana Ortiz',       'Great. It also happened to two others on my team.', 5)
) v(kind, from_sender, who, body, hours)
JOIN items i ON i.title LIKE 'Sunday shifts%' AND i.org_id = (SELECT org FROM demo);

COMMIT;
