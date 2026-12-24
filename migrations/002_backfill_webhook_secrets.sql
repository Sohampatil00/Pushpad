UPDATE projects
SET webhook_secret_ciphertext = digest(gen_random_bytes(32), 'sha256')
WHERE webhook_secret_ciphertext IS NULL;
