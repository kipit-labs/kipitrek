-- kipitrek 1.8.0's schema (pg_dump --schema-only of a database its AutoMigrate made), for the migration test.
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE public.email_verifications (
    user_id uuid NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.friendships (
    requester_id uuid NOT NULL,
    addressee_id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL,
    accepted_at timestamp with time zone
);
CREATE TABLE public.hike_best_efforts (
    hike_id uuid NOT NULL,
    distance_m bigint NOT NULL,
    duration_s bigint NOT NULL
);
CREATE TABLE public.hike_comments (
    id uuid NOT NULL,
    hike_id uuid NOT NULL,
    user_id uuid NOT NULL,
    body text NOT NULL,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.hike_kudos (
    hike_id uuid NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.hike_labels (
    hike_id uuid NOT NULL,
    label text NOT NULL
);
CREATE TABLE public.hike_participants (
    hike_id uuid NOT NULL,
    user_id uuid NOT NULL,
    visibility text,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.hike_tiles (
    hike_id uuid NOT NULL,
    x bigint NOT NULL,
    y bigint NOT NULL
);
CREATE TABLE public.hikes (
    id uuid NOT NULL,
    user_id uuid NOT NULL,
    name text NOT NULL,
    distance_m double precision NOT NULL,
    elevation_gain_m double precision NOT NULL,
    started_at timestamp with time zone,
    duration_s bigint NOT NULL,
    notes text DEFAULT ''::text NOT NULL,
    planned boolean DEFAULT false NOT NULL,
    visibility text,
    elevation_loss_m double precision DEFAULT 0 NOT NULL,
    min_ele_m double precision,
    max_ele_m double precision,
    moving_s bigint,
    derived_version bigint DEFAULT 0 NOT NULL,
    weather jsonb,
    weather_at timestamp with time zone,
    min_lon double precision NOT NULL,
    min_lat double precision NOT NULL,
    max_lon double precision NOT NULL,
    max_lat double precision NOT NULL,
    geom public.geometry(MultiLineStringZ,4326) NOT NULL,
    gpx_raw bytea,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.kipitid_cursors (
    issuer text NOT NULL,
    epoch text NOT NULL,
    seq bigint NOT NULL
);
CREATE TABLE public.password_resets (
    user_id uuid NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL
);
CREATE TABLE public.peaks (
    id bigint NOT NULL,
    name text NOT NULL,
    ele_m double precision,
    geom public.geometry(Point,4326) NOT NULL
);
CREATE TABLE public.sessions (
    token_hash text NOT NULL,
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    user_id uuid NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    ip text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_used_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL,
    id_token text DEFAULT ''::text NOT NULL,
    auth_at timestamp with time zone,
    admin boolean DEFAULT false NOT NULL,
    sid text DEFAULT ''::text NOT NULL
);
CREATE TABLE public.users (
    id uuid NOT NULL,
    email text,
    name text DEFAULT ''::text NOT NULL,
    password_hash text NOT NULL,
    visibility text DEFAULT 'private'::text NOT NULL,
    language text DEFAULT ''::text NOT NULL,
    email_verified_at timestamp with time zone,
    is_admin boolean DEFAULT false NOT NULL,
    banned_at timestamp with time zone,
    ban_reason text DEFAULT ''::text NOT NULL,
    invited_at timestamp with time zone,
    issuer text,
    subject text,
    kipitid_banned boolean DEFAULT false NOT NULL,
    sessions_revoked_at timestamp with time zone,
    import_owed_at timestamp with time zone,
    profile_owed_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY public.email_verifications
    ADD CONSTRAINT email_verifications_pkey PRIMARY KEY (user_id);
ALTER TABLE ONLY public.friendships
    ADD CONSTRAINT friendships_pkey PRIMARY KEY (requester_id, addressee_id);
ALTER TABLE ONLY public.hike_best_efforts
    ADD CONSTRAINT hike_best_efforts_pkey PRIMARY KEY (hike_id, distance_m);
ALTER TABLE ONLY public.hike_comments
    ADD CONSTRAINT hike_comments_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.hike_kudos
    ADD CONSTRAINT hike_kudos_pkey PRIMARY KEY (hike_id, user_id);
ALTER TABLE ONLY public.hike_labels
    ADD CONSTRAINT hike_labels_pkey PRIMARY KEY (hike_id, label);
ALTER TABLE ONLY public.hike_participants
    ADD CONSTRAINT hike_participants_pkey PRIMARY KEY (hike_id, user_id);
ALTER TABLE ONLY public.hike_tiles
    ADD CONSTRAINT hike_tiles_pkey PRIMARY KEY (hike_id, x, y);
ALTER TABLE ONLY public.hikes
    ADD CONSTRAINT hikes_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.kipitid_cursors
    ADD CONSTRAINT kipitid_cursors_pkey PRIMARY KEY (issuer);
ALTER TABLE ONLY public.password_resets
    ADD CONSTRAINT password_resets_pkey PRIMARY KEY (user_id);
ALTER TABLE ONLY public.peaks
    ADD CONSTRAINT peaks_pkey PRIMARY KEY (id);
ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (token_hash);
ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);
CREATE INDEX idx_email_verifications_expires_at ON public.email_verifications USING btree (expires_at);
CREATE UNIQUE INDEX idx_email_verifications_token_hash ON public.email_verifications USING btree (token_hash);
CREATE INDEX idx_friendships_addressee_id ON public.friendships USING btree (addressee_id);
CREATE UNIQUE INDEX idx_friendships_pair ON public.friendships USING btree (LEAST(requester_id, addressee_id), GREATEST(requester_id, addressee_id));
CREATE INDEX idx_hike_comments_hike_id ON public.hike_comments USING btree (hike_id);
CREATE INDEX idx_hike_comments_user_id ON public.hike_comments USING btree (user_id);
CREATE INDEX idx_hike_kudos_user_id ON public.hike_kudos USING btree (user_id);
CREATE INDEX idx_hike_participants_user_id ON public.hike_participants USING btree (user_id);
CREATE INDEX idx_hikes_derived_version ON public.hikes USING btree (derived_version);
CREATE INDEX idx_hikes_geom ON public.hikes USING gist (geom);
CREATE INDEX idx_hikes_started_at ON public.hikes USING btree (started_at);
CREATE INDEX idx_hikes_user_id ON public.hikes USING btree (user_id);
CREATE INDEX idx_password_resets_expires_at ON public.password_resets USING btree (expires_at);
CREATE UNIQUE INDEX idx_password_resets_token_hash ON public.password_resets USING btree (token_hash);
CREATE INDEX idx_peaks_geom ON public.peaks USING gist (geom);
CREATE INDEX idx_sessions_expires_at ON public.sessions USING btree (expires_at);
CREATE UNIQUE INDEX idx_sessions_id ON public.sessions USING btree (id);
CREATE INDEX idx_sessions_user_id ON public.sessions USING btree (user_id);
CREATE UNIQUE INDEX idx_users_email ON public.users USING btree (email);
CREATE UNIQUE INDEX idx_users_issuer_subject ON public.users USING btree (issuer, subject);
ALTER TABLE ONLY public.email_verifications
    ADD CONSTRAINT fk_email_verifications_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.friendships
    ADD CONSTRAINT fk_friendships_addressee FOREIGN KEY (addressee_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.friendships
    ADD CONSTRAINT fk_friendships_requester FOREIGN KEY (requester_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_comments
    ADD CONSTRAINT fk_hike_comments_hike FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_comments
    ADD CONSTRAINT fk_hike_comments_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_kudos
    ADD CONSTRAINT fk_hike_kudos_hike FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_kudos
    ADD CONSTRAINT fk_hike_kudos_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_participants
    ADD CONSTRAINT fk_hike_participants_hike FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_participants
    ADD CONSTRAINT fk_hike_participants_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_best_efforts
    ADD CONSTRAINT fk_hikes_best_efforts FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_labels
    ADD CONSTRAINT fk_hikes_labels FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hike_tiles
    ADD CONSTRAINT fk_hikes_tiles FOREIGN KEY (hike_id) REFERENCES public.hikes(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.hikes
    ADD CONSTRAINT fk_hikes_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.password_resets
    ADD CONSTRAINT fk_password_resets_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
