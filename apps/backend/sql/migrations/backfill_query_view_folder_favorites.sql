-- One-time data backfill BEFORE switching from inherited to independent favorites.
-- No schema changes. Do not rerun after users start independently unfavoriting items.
WITH inherited_folders AS (
    SELECT DISTINCT fav.user_id,f.id
    FROM query_view_favorites fav
    JOIN query_view_folders f ON f.id=fav.target_id OR f.parent_id=fav.target_id
    WHERE fav.kind='folder' AND f.deleted_at IS NULL
), targets AS (
    SELECT user_id,'folder' AS kind,id AS target_id FROM inherited_folders
    UNION
    SELECT f.user_id,'view',s.view_id FROM inherited_folders f
    JOIN query_view_settings s ON s.folder_id=f.id
    JOIN query_views v ON v.id=s.view_id AND v.deleted_at IS NULL
)
INSERT INTO query_view_favorites(user_id,kind,target_id)
SELECT user_id,kind,target_id FROM targets
ON CONFLICT DO NOTHING;
