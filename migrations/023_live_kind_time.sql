-- Select the live messages of some kinds in a time range directly. Without
-- this a search bounded by kind and time reads every text match of all
-- history, or every message of each recently active session, and discards
-- nearly all of them. kind leads, so grep's newest-first cursor cannot walk
-- the index in time order across kinds (see TestNoMessagesTSIndex).
-- Existing installations can build this index CONCURRENTLY before the
-- migration. Accept that prebuild only with the expected definition.
DO $$
DECLARE
  target oid := 'messages'::regclass;
  target_schema text;
  existing oid;
  compatible boolean;
BEGIN
  SELECT n.nspname INTO STRICT target_schema
    FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
   WHERE c.oid=target;
  existing := to_regclass(format('%I.messages_live_kind_ts_idx', target_schema));
  IF existing IS NULL THEN
    EXECUTE format('CREATE INDEX messages_live_kind_ts_idx ON %I.messages (kind, ts) WHERE NOT superseded AND on_active_path IS NOT FALSE', target_schema);
  ELSE
    SELECT i.indrelid=target AND a.amname='btree'
       AND i.indisvalid AND i.indisready AND i.indislive
       AND NOT i.indisunique AND NOT i.indisprimary AND NOT i.indisexclusion
       AND i.indnkeyatts=2 AND i.indnatts=2
       AND i.indkey[0]=k.attnum AND i.indkey[1]=t.attnum
       AND i.indcollation[0]=k.attcollation
       AND i.indoption[0]=0 AND i.indoption[1]=0
       AND i.indexprs IS NULL AND c.reloptions IS NULL
       AND pg_get_expr(i.indpred,i.indrelid)='((NOT superseded) AND (on_active_path IS NOT FALSE))'
      INTO compatible
      FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid
      JOIN pg_am a ON a.oid=c.relam
      JOIN pg_attribute k ON k.attrelid=target AND k.attname='kind' AND NOT k.attisdropped
      JOIN pg_attribute t ON t.attrelid=target AND t.attname='ts' AND NOT t.attisdropped
     WHERE i.indexrelid=existing;
    IF compatible IS DISTINCT FROM true THEN
      RAISE EXCEPTION 'existing messages_live_kind_ts_idx is not the required valid kind and time index';
    END IF;
  END IF;
END
$$;
