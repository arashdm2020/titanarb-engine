// SPDX-License-Identifier: BUSL-1.1
pragma solidity =0.7.6;

import 'contracts/interfaces/IAlgebraPool.sol';
import 'contracts/interfaces/IAlgebraFactory.sol';
import 'contracts/libraries/AdaptiveFee.sol';
import 'contracts/libraries/PriceMovementMath.sol';

contract AlgebraMathReference {
    function step(bool left, uint160 price, uint160 target, uint128 liquidity, int256 remaining, uint16 fee)
        external pure returns (uint160, uint256, uint256, uint256)
    {
        return PriceMovementMath.movePriceTowardsTarget(left, price, target, liquidity, remaining, fee);
    }

    function fee(uint88 volatility, uint256 volume, uint256 packed) external pure returns (uint16) {
        AdaptiveFee.Configuration memory config = AdaptiveFee.Configuration(
            uint16(packed), uint16(packed >> 16), uint32(packed >> 32), uint32(packed >> 64),
            uint16(packed >> 96), uint16(packed >> 112), uint32(packed >> 128),
            uint16(packed >> 160), uint16(packed >> 176)
        );
        return AdaptiveFee.getFee(volatility / 15, volume, config);
    }
}

contract FixtureToken {
    mapping(address => uint256) public balanceOf;
    constructor() { balanceOf[msg.sender] = 1e30; }
    function transfer(address recipient, uint256 amount) external returns (bool) {
        require(balanceOf[msg.sender] >= amount);
        balanceOf[msg.sender] -= amount;
        balanceOf[recipient] += amount;
        return true;
    }
}

contract AlgebraPoolReference {
    IAlgebraPool public pool;

    function setup(address factory) external {
        FixtureToken a = new FixtureToken();
        FixtureToken b = new FixtureToken();
        pool = IAlgebraPool(IAlgebraFactory(factory).createPool(address(a), address(b)));
        pool.initialize(uint160(1) << 96);
        for (int24 tick = 60; tick <= 180; tick += 60) {
            pool.mint(address(this), address(this), -tick, tick, 1_000_000, "");
        }
        pool.mint(address(this), address(this), -300, -240, 1_000_000, "");
        pool.mint(address(this), address(this), 240, 300, 1_000_000, "");
    }

    function algebraMintCallback(uint256 a, uint256 b, bytes calldata) external { pay(a, b); }
    function algebraSwapCallback(int256 a, int256 b, bytes calldata) external {
        pay(a > 0 ? uint256(a) : 0, b > 0 ? uint256(b) : 0);
    }
    function pay(uint256 a, uint256 b) private {
        require(msg.sender == address(pool));
        if (a != 0) require(FixtureToken(pool.token0()).transfer(msg.sender, a));
        if (b != 0) require(FixtureToken(pool.token1()).transfer(msg.sender, b));
    }

    function quote(bool left, int256 amount, uint160 limit) external returns (uint256 consumed, uint256 output) {
        (int256 a, int256 b) = pool.swap(address(this), left, amount, limit, "");
        return left ? (uint256(a), uint256(-b)) : (uint256(b), uint256(-a));
    }
}
