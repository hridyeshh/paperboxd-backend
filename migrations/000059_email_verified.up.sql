-- Whether the account's owner has proved they hold its email: an emailed code, a reset link, or Google or Apple
-- vouching for it. Accounts made with a bare email and password (POST /api/v1/auth/register,
-- /api/mobile/auth/register) start unproved; the first proof claims them (auth.Handler.claim): the password goes and
-- every session ends, so whoever signed up with someone else's address loses the account to its owner. Accounts that
-- existed before this column are taken as proved; new rows default to unproved, so an insert that forgets the column
-- fails safe.
ALTER TABLE users ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE users ALTER COLUMN email_verified SET DEFAULT false;

-- Access tokens issued before this moment are refused (middleware.SessionLive): set when an account is claimed or its
-- password is reset. JWTs can't be recalled, so this is how they end early. Whole seconds, like a JWT's iat.
ALTER TABLE users ADD COLUMN sessions_valid_after TIMESTAMPTZ;
