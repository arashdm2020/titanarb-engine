// SPDX-License-Identifier: GPL-2.0-or-later
pragma solidity =0.7.6;

import "package/contracts/interfaces/IUniswapV3Pool.sol";
import "package/contracts/interfaces/IUniswapV3Factory.sol";

contract FixtureToken {
    mapping(address => uint256) public balanceOf;

    constructor() {
        balanceOf[msg.sender] = 1e30;
    }

    function transfer(address recipient, uint256 amount) external returns (bool) {
        require(balanceOf[msg.sender] >= amount);
        balanceOf[msg.sender] -= amount;
        balanceOf[recipient] += amount;
        return true;
    }
}

contract PoolReference {
    IUniswapV3Pool private pool;

    function setup(address factory) external {
        setupTier(factory, 10000, 200);
    }

    function setupTier(address factory, uint24 fee, int24 spacing) public {
        FixtureToken a = new FixtureToken();
        FixtureToken b = new FixtureToken();
        pool = IUniswapV3Pool(IUniswapV3Factory(factory).createPool(address(a), address(b), fee));
        require(pool.tickSpacing() == spacing);
        pool.initialize(uint160(1) << 96);
        pool.mint(address(this), -3 * spacing, 3 * spacing, 10000, "");
        pool.mint(address(this), -2 * spacing, 2 * spacing, 10000, "");
        pool.mint(address(this), -spacing, spacing, 10000, "");
    }

    function bitmap(int16 word) external view returns (uint256) {
        return pool.tickBitmap(word);
    }

    function tickState(int24 tick) external view returns (uint128 gross, int128 net) {
        (gross, net,,,,,,) = pool.ticks(tick);
    }

    function uniswapV3MintCallback(uint256 a, uint256 b, bytes calldata) external {
        pay(a, b);
    }

    function uniswapV3SwapCallback(int256 a, int256 b, bytes calldata) external {
        pay(a > 0 ? uint256(a) : 0, b > 0 ? uint256(b) : 0);
    }

    function pay(uint256 a, uint256 b) private {
        require(msg.sender == address(pool));
        if (a != 0) require(FixtureToken(pool.token0()).transfer(msg.sender, a));
        if (b != 0) require(FixtureToken(pool.token1()).transfer(msg.sender, b));
    }

    function quote(bool left, int256 amount, uint160 limit)
        external returns (uint256 consumed, uint256 output, uint160 price, int24 tick, uint128 liquidity)
    {
        (int256 a, int256 b) = pool.swap(address(this), left, amount, limit, "");
        consumed = uint256(left ? a : b);
        output = uint256(left ? -b : -a);
        (price, tick,,,,,) = pool.slot0();
        liquidity = pool.liquidity();
    }
}
