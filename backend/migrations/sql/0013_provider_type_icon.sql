UPDATE providers SET config = config - 'icon' WHERE config ? 'icon';

ALTER TABLE providers ADD CONSTRAINT providers_no_custom_icon
    CHECK (NOT (config ? 'icon'));
