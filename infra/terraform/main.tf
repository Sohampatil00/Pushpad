data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_ami" "amazon_linux" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023*-x86_64"]
  }

  filter {
    name   = "state"
    values = ["available"]
  }
}

resource "random_password" "encryption_key" {
  length  = 64
  special = false
}

resource "aws_secretsmanager_secret" "runtime" {
  name                    = "pushpad/${var.environment}/runtime"
  description             = "Pushpad runtime encryption material"
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret_version" "runtime" {
  secret_id = aws_secretsmanager_secret.runtime.id
  secret_string = jsonencode({
    encryption_key = random_password.encryption_key.result
  })
}

resource "aws_secretsmanager_secret_rotation" "runtime" {
  count               = var.enable_secret_rotation && var.rotation_lambda_arn != "" ? 1 : 0
  secret_id           = aws_secretsmanager_secret.runtime.id
  rotation_lambda_arn = var.rotation_lambda_arn

  rotation_rules {
    automatically_after_days = 30
  }
}

resource "aws_vpc" "pushpad" {
  cidr_block           = "10.42.0.0/16"
  enable_dns_support   = true
  enable_dns_hostnames = true
}

resource "aws_subnet" "public" {
  vpc_id                  = aws_vpc.pushpad.id
  cidr_block              = "10.42.1.0/24"
  availability_zone       = data.aws_availability_zones.available.names[0]
  map_public_ip_on_launch = true
}

resource "aws_internet_gateway" "pushpad" {
  vpc_id = aws_vpc.pushpad.id
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.pushpad.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.pushpad.id
  }
}

resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.public.id
  route_table_id = aws_route_table.public.id
}

resource "aws_security_group" "pushpad" {
  name        = "pushpad-${var.environment}"
  description = "Pushpad staging ingress"
  vpc_id      = aws_vpc.pushpad.id

  ingress {
    description = "HTTP"
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  ingress {
    description = "HTTPS"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  ingress {
    description = "SSH from administrator"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = [var.admin_cidr]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_ecr_repository" "pushpad" {
  name                 = var.ecr_repository_name
  image_tag_mutability = "IMMUTABLE"

  image_scanning_configuration {
    scan_on_push = true
  }

  encryption_configuration {
    encryption_type = "AES256"
  }
}

resource "aws_ecr_lifecycle_policy" "pushpad" {
  repository = aws_ecr_repository.pushpad.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "Keep the newest 20 images"
      selection = {
        tagStatus   = "any"
        countType   = "imageCountMoreThan"
        countNumber = 20
      }
      action = { type = "expire" }
    }]
  })
}

resource "aws_subnet" "database_a" {
  count             = var.enable_rds ? 1 : 0
  vpc_id            = aws_vpc.pushpad.id
  cidr_block        = "10.42.10.0/24"
  availability_zone = data.aws_availability_zones.available.names[0]
}

resource "aws_subnet" "database_b" {
  count             = var.enable_rds ? 1 : 0
  vpc_id            = aws_vpc.pushpad.id
  cidr_block        = "10.42.11.0/24"
  availability_zone = data.aws_availability_zones.available.names[1]
}

resource "aws_security_group" "database" {
  count       = var.enable_rds ? 1 : 0
  name        = "pushpad-${var.environment}-database"
  description = "PostgreSQL access from the Pushpad EC2 host"
  vpc_id      = aws_vpc.pushpad.id

  ingress {
    description     = "PostgreSQL from Pushpad host"
    from_port       = 5432
    to_port         = 5432
    protocol        = "tcp"
    security_groups = [aws_security_group.pushpad.id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_db_subnet_group" "pushpad" {
  count      = var.enable_rds ? 1 : 0
  name       = "pushpad-${var.environment}"
  subnet_ids = [aws_subnet.database_a[0].id, aws_subnet.database_b[0].id]
}

resource "aws_db_instance" "pushpad" {
  count                  = var.enable_rds ? 1 : 0
  identifier             = "pushpad-${var.environment}"
  engine                 = "postgres"
  engine_version         = "16"
  instance_class         = var.db_instance_class
  allocated_storage      = 20
  max_allocated_storage  = 50
  storage_type           = "gp3"
  storage_encrypted      = true
  db_name                = "pushpad"
  username               = "pushpad"
  manage_master_user_password = true
  port                   = 5432
  publicly_accessible    = false
  multi_az               = false
  skip_final_snapshot    = true
  deletion_protection    = false
  backup_retention_period = 1
  db_subnet_group_name   = aws_db_subnet_group.pushpad[0].name
  vpc_security_group_ids = [aws_security_group.database[0].id]
}

resource "aws_iam_role" "ec2" {
  name = "pushpad-${var.environment}-ec2"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "ec2.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_iam_instance_profile" "ec2" {
  name = "pushpad-${var.environment}-ec2"
  role = aws_iam_role.ec2.name
}

resource "aws_iam_role_policy" "ecr_read" {
  name = "pushpad-${var.environment}-ecr-read"
  role = aws_iam_role.ec2.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect = "Allow"
      Action = ["ecr:GetAuthorizationToken"]
      Resource = "*"
      }, {
      Effect = "Allow"
      Action = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"]
      Resource = aws_ecr_repository.pushpad.arn
    }]
  })
}

resource "aws_iam_role_policy" "secrets_read" {
  name = "pushpad-${var.environment}-secrets-read"
  role = aws_iam_role.ec2.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect = "Allow"
      Action = ["secretsmanager:GetSecretValue", "secretsmanager:DescribeSecret"]
      Resource = concat(
        [aws_secretsmanager_secret.runtime.arn],
        var.enable_rds ? [aws_db_instance.pushpad[0].master_user_secret[0].secret_arn] : []
      )
    }]
  })
}

resource "aws_instance" "pushpad" {
  ami                         = data.aws_ami.amazon_linux.id
  instance_type               = var.instance_type
  subnet_id                   = aws_subnet.public.id
  vpc_security_group_ids      = [aws_security_group.pushpad.id]
  key_name                    = var.ssh_key_name
  iam_instance_profile        = aws_iam_instance_profile.ec2.name
  associate_public_ip_address = true

  user_data = templatefile("${path.module}/user-data.sh.tftpl", {
    repository_url = var.project_repository_url
    ecr_repository  = aws_ecr_repository.pushpad.repository_url
    runtime_secret_arn = aws_secretsmanager_secret.runtime.arn
    database_secret_arn = var.enable_rds ? aws_db_instance.pushpad[0].master_user_secret[0].secret_arn : ""
  })

  root_block_device {
    volume_type           = "gp3"
    volume_size           = 30
    delete_on_termination = true
    encrypted             = true
  }
}

resource "aws_eip" "pushpad" {
  domain   = "vpc"
  instance = aws_instance.pushpad.id
}
