-- PostgreSQL schema, from eim-server migrations 000021/000022 (GPL-2.0-only)
BEGIN;

-- 离线导入的小区位置, 按 MCC 整批替换; mcc 与 mnc 按数值存
CREATE TABLE IF NOT EXISTS public.cell_location (
    radio text NOT NULL,
    mcc integer NOT NULL,
    mnc integer NOT NULL,
    lac integer NOT NULL,
    cell_id bigint NOT NULL,
    lat double precision NOT NULL,
    lon double precision NOT NULL,
    range_m integer NOT NULL,
    CONSTRAINT cell_location_pkey PRIMARY KEY (radio, mcc, mnc, lac, cell_id),
    CONSTRAINT cell_location_radio_check CHECK ((radio = ANY (ARRAY['gsm'::text, 'lte'::text, 'nr'::text])))
);

-- 导入数据里没有的小区向外部位置服务逐个补查的结果; lat、lon、range_m 都为空表示查不到, checked_at 用来决定查不到的何时再问
CREATE TABLE IF NOT EXISTS public.cell_lookup (
    radio text NOT NULL,
    mcc integer NOT NULL,
    mnc integer NOT NULL,
    lac integer NOT NULL,
    cell_id bigint NOT NULL,
    lat double precision,
    lon double precision,
    range_m integer,
    checked_at timestamp with time zone NOT NULL,
    CONSTRAINT cell_lookup_pkey PRIMARY KEY (radio, mcc, mnc, lac, cell_id),
    CONSTRAINT cell_lookup_radio_check CHECK ((radio = ANY (ARRAY['gsm'::text, 'lte'::text, 'nr'::text]))),
    CONSTRAINT cell_lookup_found_check CHECK ((((lat IS NULL) = (lon IS NULL)) AND ((lat IS NULL) = (range_m IS NULL))))
);

-- 位置区对不上时只按制式、MCC、MNC 与 cell_id 找唯一的一条
CREATE INDEX IF NOT EXISTS cell_location_cell_id_idx ON public.cell_location USING btree (radio, mcc, mnc, cell_id);

COMMIT;
