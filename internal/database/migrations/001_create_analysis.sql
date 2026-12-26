create type analysis_state as enum ('ANALYZING', 'COMPLETED', 'FAILED');

create table analysis (
  id                 uuid primary key default gen_random_uuid(),
  filename           text not null check (char_length(filename) > 0),
  analysis_state     analysis_state not null default 'ANALYZING',
  messages_processed bigint not null default 0 check (messages_processed >= 0),
  messages_skipped   bigint not null default 0 check (messages_skipped >= 0),
  error              text check (char_length(error) > 0),
  created_at         timestamptz not null default now(),
  heartbeat_at       timestamptz not null default now(),
  finished_at        timestamptz
);

create index analysis_created_at
  on analysis (created_at desc, id);

create table analysis_sender (
  analysis_id   uuid   not null references analysis (id) on delete cascade,
  sender        text   not null check (char_length(sender) > 0),
  message_count bigint not null check (message_count > 0),
  primary key (analysis_id, sender)
);

create index analysis_sender_top
  on analysis_sender (analysis_id, message_count desc, sender);

create index analysis_analyzing_heartbeat
  on analysis (heartbeat_at)
  where analysis_state = 'ANALYZING';

grant select, insert, update on analysis, analysis_sender to analyzerapp;
