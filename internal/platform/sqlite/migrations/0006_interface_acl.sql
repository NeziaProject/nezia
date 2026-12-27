-- F-02: Per-interface Stealth Source-IP ACLs (IPv4/IPv6 CIDRs).
ALTER TABLE node_interfaces ADD COLUMN allowed_sources TEXT NOT NULL DEFAULT '[]';
